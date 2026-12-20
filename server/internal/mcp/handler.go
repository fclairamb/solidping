package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/checkgroups"
	"github.com/fclairamb/solidping/server/internal/handlers/checkrunnow"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/handlers/checktypes"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	knowledgehandlers "github.com/fclairamb/solidping/server/internal/handlers/knowledge"
	"github.com/fclairamb/solidping/server/internal/handlers/maintenancewindows"
	regionshandler "github.com/fclairamb/solidping/server/internal/handlers/regions"
	"github.com/fclairamb/solidping/server/internal/handlers/results"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspages"
	"github.com/fclairamb/solidping/server/internal/handlers/statusupdates"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/knowledge"
	"github.com/fclairamb/solidping/server/internal/maintenance"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/realtime"
	"github.com/fclairamb/solidping/server/internal/testruns"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
	"github.com/fclairamb/solidping/server/internal/version"
)

const (
	sessionTTL      = time.Hour
	cleanupInterval = 5 * time.Minute
)

// MCP protocol versions we can speak. 2025-06-18 is the latest we implement
// — it is the revision that introduced tool annotations, outputSchema and
// structuredContent, all of which this server now provides. Add newer
// entries to the front of supportedProtocolVersions as they ship.
const (
	protocolVersion2025_03_26 = "2025-03-26"
	protocolVersion2025_06_18 = "2025-06-18"
)

// negotiateProtocolVersion returns the version we should advertise to a
// client that requested clientVersion. Per the MCP spec: if we support the
// requested version, return it; otherwise return our latest. The client
// is responsible for disconnecting if it cannot speak what we returned.
func negotiateProtocolVersion(clientVersion string) string {
	supported := []string{
		protocolVersion2025_06_18,
		protocolVersion2025_03_26,
	}

	if clientVersion != "" {
		for _, v := range supported {
			if v == clientVersion {
				return v
			}
		}
	}

	return supported[0]
}

type session struct {
	id              string
	protocolVersion string
	clientInfo      ClientInfo
	orgSlug         string
	createdAt       time.Time
	lastUsed        time.Time
}

// Handler handles MCP requests over Streamable HTTP.
type Handler struct {
	checksSvc       *checks.Service
	checkTypesSvc   *checktypes.Service
	resultsSvc      *results.Service
	incidentsSvc    *incidents.Service
	eventsSvc       *events.Service
	statusPagesSvc  *statuspages.Service
	maintenanceSvc  *maintenancewindows.Service
	integrationsSvc *integrations.Service
	checkGroupsSvc  *checkgroups.Service
	knowledgeSvc    *knowledgehandlers.Service
	runNowSvc       *checkrunnow.Service
	regionsSvc      *regionshandler.Service
	// publicationsSvc manages the status-page incident publication overlay
	// (spec 2026-08-19-08). No scheduler and no subscriber notifier are wired
	// here: the MCP surface performs OPERATOR actions (publish this incident,
	// post this update), and the auto-publish pipeline belongs to the server.
	publicationsSvc *incidentpublications.Service
	dbService       db.Service
	// baseURL is the public base URL, used only to build the icon URL on the
	// static server card. Empty when no config is available (tests).
	baseURL string

	// scriptRunner runs the js authoring probes (run_js_script, fetch_page,
	// browser_snapshot). Defaults to a runner behind this config's egress
	// policy; the server swaps in its shared one.
	scriptRunner probeRunner
	// probeLimiter admits the probes under the process-wide test-run caps
	// (spec 2026-11-19-03), shared with POST …/checks/test-run. Built lazily
	// when the server did not hand one over.
	probeLimiter     *testruns.Limiter
	probeLimiterOnce sync.Once

	sessions sync.Map // map[string]*session
	// tools is every registered definition, listed or legacy alias; toolMap
	// resolves every one of those names; toolsets tags each name with the
	// toolset that lists it. All three are written once, in registerTools.
	tools    []ToolDefinition
	toolMap  map[string]toolFunc
	toolsets map[string]string

	cancel context.CancelFunc
}

// SetMaintenanceResolver shares the process-wide maintenance resolver
// (issue #1615): the MCP surface opens and resolves incidents through its own
// incidents.Service, and window writes must reach it on the next result
// instead of up to maintenance.CacheTTL later. Nil-safe both ways.
func (h *Handler) SetMaintenanceResolver(resolver *maintenance.Resolver) {
	if resolver != nil && h.incidentsSvc != nil {
		h.incidentsSvc.SetMaintenanceResolver(resolver)
	}
}

// SetMaintenanceCacheInvalidator wires the shared resolver into the MCP
// surface's own maintenance-window, checks and check-group services, so window
// writes and group moves made through MCP invalidate it too (issues #1615,
// #1627). Nil-safe both ways.
func (h *Handler) SetMaintenanceCacheInvalidator(inv maintenancewindows.MaintenanceCacheInvalidator) {
	if inv == nil {
		return
	}
	if h.maintenanceSvc != nil {
		h.maintenanceSvc.SetMaintenanceCacheInvalidator(inv)
	}
	if h.checksSvc != nil {
		h.checksSvc.SetMaintenanceCacheInvalidator(inv)
	}
	if h.checkGroupsSvc != nil {
		h.checkGroupsSvc.SetMaintenanceCacheInvalidator(inv)
	}
}

type toolFunc func(ctx context.Context, orgSlug string, args map[string]any) ToolCallResult

// NewHandler creates a new MCP handler. rt may be nil (realtime disabled) —
// hint publishing is a nil-safe no-op then. cfg is the app config; it is
// threaded into integrationsSvc so that surface behaves identically to the
// HTTP integrations handler — notably the Twilio credential-verification
// test-run bypass (RunMode == "test"), which otherwise would make a live
// Twilio call for every MCP-created Twilio connection regardless of run mode.
func NewHandler(
	dbService db.Service,
	eventNotifier notifier.EventNotifier,
	jobSvc jobsvc.Service,
	checkTypesSvc *checktypes.Service,
	creds credentials.Service,
	entSvc *entcore.Service,
	rtPub *realtime.Publisher,
	cfg *config.Config,
) *Handler {
	// The MCP surface opens and resolves incidents through the same rollup
	// gate as the worker, so it needs the operator-configured per-check
	// timeout too: without it the confirmation-hold cap here would silently
	// use incidents.DefaultCheckTimeoutFallback and disagree with every other
	// ingest path on the same check. cfg may be nil in tests — the setter
	// ignores the resulting zero and the fallback stands.
	incidentsSvc := incidents.NewService(dbService, jobSvc, clock.Real{}, rtPub)
	if cfg != nil {
		incidentsSvc.SetDefaultCheckTimeout(cfg.Server.Scheduling.CheckTimeout())
	}

	checksSvc := checks.NewService(dbService, eventNotifier, creds, entSvc)
	if cfg != nil {
		checksSvc.SetDeploymentMode(cfg.Deployment.Mode)
		checksSvc.SetEnvRefAllow(cfg.EnvRefAllowed)
		checksSvc.SetLocalSocketAllowlist(cfg.Checkers.UnixSocketPaths)
		checksSvc.SetDockerSocketAllowlist(cfg.Checkers.DockerSocketPaths)
	}

	handler := &Handler{
		checksSvc:     checksSvc,
		checkTypesSvc: checkTypesSvc,
		resultsSvc:    results.NewService(dbService, cfg),
		incidentsSvc:  incidentsSvc,
		eventsSvc:     events.NewService(dbService),
		// nil cfg: the MCP surface has no app config to hand; the uptime-bar
		// raw clamp and safety caps this feeds fall back to the live
		// performance.* parameters and then the documented retention defaults
		// (see statuspages.Service.uptimebarHints).
		statusPagesSvc: statuspages.NewService(dbService, nil, nil),
		maintenanceSvc: maintenancewindows.NewService(dbService),
		// nil registry: the MCP surface manages integrations but does not
		// dispatch test notifications, which is the only path needing it. cfg
		// IS passed (see doc comment above) — integrations.Service uses it
		// only for the Twilio test-run verification bypass today.
		integrationsSvc: integrations.NewService(dbService, creds, nil, cfg),
		checkGroupsSvc:  checkgroups.NewService(dbService),
		knowledgeSvc:    knowledgehandlers.NewService(dbService),
		runNowSvc:       checkrunnow.NewService(dbService, eventNotifier, clock.Real{}),
		regionsSvc:      regionshandler.NewService(dbService),
		publicationsSvc: incidentpublications.NewService(dbService, clock.Real{}, rtPub),
		dbService:       dbService,
		scriptRunner:    defaultScriptRunner(cfg),
	}

	// A check created over MCP has to land on a dynamic status page section
	// exactly like one created from the dashboard (spec 2026-08-29-11).
	handler.checksSvc.SetStatusPageReconciler(handler.statusPagesSvc)
	// update_check can turn degraded detection off; its open degraded incident
	// closes in the same call, exactly as over the HTTP API (spec 2026-09-24-08).
	handler.checksSvc.SetDegradedIncidentResolver(incidentsSvc)
	// delete_check tells whoever was paged that the check's incident closed,
	// exactly as over the HTTP API (spec 2026-10-08-02).
	handler.checksSvc.SetCheckDeletedIncidentNotifier(incidentsSvc)
	handler.checksSvc.SetCheckDisableIncidentResolver(incidentsSvc)

	if cfg != nil {
		handler.baseURL = cfg.Server.BaseURL
	}

	handler.registerTools()

	return handler
}

// Start begins background goroutines (session cleanup).
func (h *Handler) Start(ctx context.Context) {
	cleanupCtx, cancel := context.WithCancel(ctx)
	h.cancel = cancel
	go h.cleanupLoop(cleanupCtx)
}

// Stop stops the handler's background goroutines.
func (h *Handler) Stop() {
	if h.cancel != nil {
		h.cancel()
	}
}

// dashboardMCPPath is where a browser hitting GET on the MCP endpoint is
// sent: the dashboard's org-less MCP setup route, which resolves the org
// client-side and forwards to /orgs/$org/mcp. The from=get search param keys
// the contextual "you opened the API endpoint in a browser" hint.
const dashboardMCPPath = config.DashboardBasePath + "/mcp?from=get"

// allowedMCPMethods is the Allow header value advertised on 405 responses:
// the methods the MCP endpoint actually implements.
const allowedMCPMethods = "POST, DELETE"

// acceptsEventStream reports whether the Accept header explicitly lists
// text/event-stream — the signature of an MCP client opening a listening
// stream (Streamable HTTP GET). Browser Accept lists (text/html,...,*/*)
// never name it explicitly, so wildcards intentionally don't match.
func acceptsEventStream(accept string) bool {
	for _, part := range strings.Split(accept, ",") {
		mediaType, _, _ := strings.Cut(strings.TrimSpace(part), ";")
		if strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream") {
			return true
		}
	}

	return false
}

// HandleGet handles GET on the MCP endpoint. The Streamable HTTP transport
// expects GET to either open an SSE stream for server-initiated messages or
// return 405 Method Not Allowed. We don't support server-initiated streams,
// so MCP clients (Accept: text/event-stream) get the spec answer, while a
// human in a browser gets a redirect to the dashboard page that explains how
// to actually connect a client. Unauthenticated by design: a browser hitting
// the URL has no token, and the redirect leaks nothing.
func (h *Handler) HandleGet(writer http.ResponseWriter, req *http.Request) error {
	if acceptsEventStream(req.Header.Get("Accept")) {
		writer.Header().Set("Allow", allowedMCPMethods)

		return writeJSON(writer, http.StatusMethodNotAllowed, base.ErrorResponse{
			Title:  "SSE streams are not supported on this MCP endpoint",
			Code:   string(base.ErrorCodeMethodNotAllowed),
			Detail: "Send JSON-RPC requests with POST; GET streaming is not implemented.",
		})
	}

	http.Redirect(writer, req, dashboardMCPPath, http.StatusFound)

	return nil
}

// HandleDelete terminates the MCP session named by the Mcp-Session-Id header
// (Streamable HTTP explicit session termination). Auth is enforced by
// RequireMCPAuth at the route; the session must belong to the caller's org.
func (h *Handler) HandleDelete(writer http.ResponseWriter, req *http.Request) error {
	claims, ok := middleware.GetClaimsFromContext(req.Context())
	if !ok {
		return writeJSON(writer, http.StatusUnauthorized, base.ErrorResponse{
			Title: "Authentication required",
			Code:  string(base.ErrorCodeUnauthorized),
		})
	}

	sessionID := req.Header.Get("Mcp-Session-Id")
	if sessionID == "" {
		return writeJSON(writer, http.StatusBadRequest, base.ErrorResponse{
			Title: "Mcp-Session-Id header is required",
			Code:  string(base.ErrorCodeValidationError),
		})
	}

	value, found := h.sessions.Load(sessionID)
	if found {
		// A session from another org is indistinguishable from a missing one
		// so cross-org probing can't confirm session IDs exist.
		sess, isSession := value.(*session)
		found = isSession && sess.orgSlug == claims.OrgSlug
	}

	if !found {
		return writeJSON(writer, http.StatusNotFound, base.ErrorResponse{
			Title: "Unknown MCP session",
			Code:  string(base.ErrorCodeNotFound),
		})
	}

	h.sessions.Delete(sessionID)
	writer.WriteHeader(http.StatusNoContent)

	return nil
}

// Handle handles an MCP HTTP request.
func (h *Handler) Handle(writer http.ResponseWriter, req *http.Request) error {
	if req.Method != http.MethodPost {
		writer.WriteHeader(http.StatusMethodNotAllowed)
		return nil
	}

	// Extract org slug from authenticated claims. An unauthenticated request
	// only reaches this handler when AllowAnonymousHandshake let it through,
	// i.e. for the handshake methods; the method check below is the second,
	// independent layer of that decision — it does not trust the routing.
	claims, authenticated := middleware.GetClaimsFromContext(req.Context())

	if authenticated && !hasMCPAccess(claims) {
		return writeJSON(writer, http.StatusForbidden,
			errorResponse(nil, CodeForbidden, "Token lacks mcp or mcp:read scope"))
	}

	var rpcReq Request
	if err := json.NewDecoder(req.Body).Decode(&rpcReq); err != nil {
		return writeJSON(writer, http.StatusOK,
			errorResponse(nil, CodeParseError, "Parse error"))
	}

	if rpcReq.JSONRPC != jsonRPCVersion {
		return writeJSON(writer, http.StatusOK,
			errorResponse(rpcReq.ID, CodeInvalidRequest, "Invalid JSON-RPC version"))
	}

	// ?toolsets= only shapes tools/list (spec 2026-10-12-06). A client sends
	// it on every POST since it is part of the endpoint URL, so it is read per
	// request and never stored on the handler or the session.
	selection, err := parseToolsets(req.URL.Query().Get(ToolsetsQueryParam))
	if err != nil {
		return writeJSON(writer, http.StatusOK,
			errorResponse(rpcReq.ID, CodeInvalidParams, err.Error()))
	}

	ctx := withToolsets(req.Context(), selection)
	req = req.WithContext(ctx)

	if !authenticated {
		return h.handleAnonymous(writer, req, &rpcReq)
	}

	resp, statusCode := h.dispatch(ctx, &rpcReq, claims.OrgSlug, claims, writer)
	if resp == nil {
		return nil
	}

	return writeJSON(writer, statusCode, resp)
}

// handleAnonymous serves the credential-free MCP handshake and refuses
// everything else with 401.
//
// It deliberately does NOT go through dispatch: the anonymous surface is an
// explicit two-entry switch, so a method added to dispatch later cannot become
// anonymously reachable by accident. There is no org here — nothing this path
// answers is org-derived.
func (h *Handler) handleAnonymous(writer http.ResponseWriter, req *http.Request, rpcReq *Request) error {
	switch rpcReq.Method {
	case methodInitialize:
		resp, statusCode := h.handleInitialize(req.Context(), rpcReq, "", writer, false)
		if resp == nil {
			return nil
		}

		return writeJSON(writer, statusCode, resp)
	case methodInitialized:
		writer.WriteHeader(http.StatusAccepted)

		return nil
	default:
		return writeJSON(writer, http.StatusUnauthorized,
			errorResponse(rpcReq.ID, CodeInvalidRequest, "Authentication required"))
	}
}

func (h *Handler) dispatch(
	ctx context.Context, req *Request, orgSlug string,
	claims *auth.Claims, writer http.ResponseWriter,
) (*Response, int) {
	switch req.Method {
	case methodInitialize:
		return h.handleInitialize(ctx, req, orgSlug, writer, true)
	case methodInitialized:
		writer.WriteHeader(http.StatusAccepted)
		return nil, 0
	case methodPing:
		resp := successResponse(req.ID, map[string]any{})
		return &resp, http.StatusOK
	case methodToolsList:
		return h.handleToolsList(ctx, req)
	case methodToolsCall:
		return h.handleToolsCall(ctx, req, orgSlug, claims)
	case methodResourcesList:
		return h.handleResourcesList(req)
	case methodResourcesRead:
		return h.handleResourcesRead(ctx, req, orgSlug)
	case methodResourceTemplatesList:
		return h.handleResourceTemplatesList(req)
	case methodPromptsList:
		return h.handlePromptsList(req)
	case methodPromptsGet:
		return h.handlePromptsGet(req)
	default:
		resp := errorResponse(req.ID, CodeMethodNotFound, "Method not found")
		return &resp, http.StatusOK
	}
}

// handleInitialize answers the MCP handshake. withSession is false on the
// anonymous path: an unauthenticated probe gets the same protocol version,
// capability flags and ServerInfo as anyone else, but mints no session and no
// `Mcp-Session-Id`. Nothing anonymous may therefore leave state behind for a
// later call to reuse, and a probe loop cannot grow the session map.
func (h *Handler) handleInitialize(
	ctx context.Context, req *Request, orgSlug string, writer http.ResponseWriter, withSession bool,
) (*Response, int) {
	var params InitializeParams
	if req.Params != nil {
		if err := json.Unmarshal(req.Params, &params); err != nil {
			resp := errorResponse(req.ID, CodeInvalidParams, "Invalid params")
			return &resp, http.StatusOK
		}
	}

	negotiated := negotiateProtocolVersion(params.ProtocolVersion)
	if params.ProtocolVersion != "" && negotiated != params.ProtocolVersion {
		slog.InfoContext(ctx, "MCP version negotiation fallback",
			"clientRequested", params.ProtocolVersion,
			"serverReturned", negotiated)
	}

	if withSession {
		sessionID := uuid.New().String()
		now := time.Now()
		h.sessions.Store(sessionID, &session{
			id:              sessionID,
			protocolVersion: negotiated,
			clientInfo:      params.ClientInfo,
			orgSlug:         orgSlug,
			createdAt:       now,
			lastUsed:        now,
		})

		writer.Header().Set("Mcp-Session-Id", sessionID)
	}

	resp := successResponse(req.ID, InitializeResult{
		ProtocolVersion: negotiated,
		Capabilities: ServerCaps{
			Tools:     &ToolsCap{},
			Resources: &ResourcesCap{},
			Prompts:   &PromptsCap{},
		},
		// The link-time build version (Dockerfile ldflags); "dev" locally.
		ServerInfo:   ServerInfo{Name: "solidping", Version: version.Version},
		Instructions: serverInstructions,
	})

	return &resp, http.StatusOK
}

func (h *Handler) handleToolsList(ctx context.Context, req *Request) (*Response, int) {
	resp := successResponse(req.ID, ToolsListResult{Tools: h.listTools(toolsetsFromContext(ctx))})
	return &resp, http.StatusOK
}

// agentToolCall runs a mutating tool for an AI agent token: write_knowledge
// only, refused otherwise.
func agentToolCall(
	ctx context.Context, id any, orgSlug string, params *ToolCallParams, toolFn toolFunc,
) (*Response, int) {
	if params.Name != toolWriteKnowledge {
		resp := errorResponse(id, CodeForbidden, "An AI agent token only writes with "+toolWriteKnowledge)
		return &resp, http.StatusOK
	}

	resp := successResponse(id, toolFn(ctx, orgSlug, params.Arguments))

	return &resp, http.StatusOK
}

func (h *Handler) handleToolsCall(
	ctx context.Context, req *Request, orgSlug string, claims *auth.Claims,
) (*Response, int) {
	var params ToolCallParams
	if err := json.Unmarshal(req.Params, &params); err != nil {
		resp := errorResponse(req.ID, CodeInvalidParams, "Invalid params")
		return &resp, http.StatusOK
	}

	toolFn, ok := h.toolMap[params.Name]
	if !ok {
		resp := errorResponse(req.ID, CodeMethodNotFound, "Unknown tool: "+params.Name)
		return &resp, http.StatusOK
	}

	// One decision feeds all three gates (spec 2026-10-12-06): the access
	// table, keyed on the tool name and, for a manage_* tool, its action.
	// A tool merely absent from the listed toolsets is gated identically.
	// The service-account user of an AI agent integration (spec
	// 2026-12-11-12): its events say so, and its writes follow the agent rules.
	agentUser := h.agentUser(ctx, claims)
	if agentUser != nil {
		ctx = withAgentActor(ctx, agentUser)
	}

	if toolMutates(params.Name, params.Arguments) {
		// Scope gate: was this credential minted for writing at all? The
		// knowledge:write scope opens write_knowledge alone.
		knowledgeGrant := params.Name == toolWriteKnowledge && hasScope(claims, scopeKnowledgeWrite)
		if isMCPReadOnly(claims) && !knowledgeGrant {
			resp := errorResponse(req.ID, CodeForbidden,
				"Tool "+params.Name+" requires the mcp scope; current token has mcp:read only")
			return &resp, http.StatusOK
		}

		// Demo gate: the shared public demo may create, edit and delete
		// checks (ownership enforced in checks.Service) and nothing else.
		if demoToolRefused(claims, params.Name, params.Arguments) {
			resp := demoRefusalResponse(req.ID)
			return &resp, http.StatusOK
		}

		// An AI agent writes notes and nothing else, whatever its token says;
		// the knowledge service holds it to its own notes. It is no person
		// with a role, so the role gate below does not apply to it.
		if agentUser != nil {
			return agentToolCall(ctx, req.ID, orgSlug, &params, toolFn)
		}

		// Role gate: may the human behind it write at all? A full-scope PAT
		// belonging to a `viewer` would otherwise reach the services directly,
		// bypassing the REST write floor entirely.
		if denial := h.mutationRoleDenial(ctx, orgSlug, params.Name, claims); denial != "" {
			resp := errorResponse(req.ID, CodeForbidden, denial)
			return &resp, http.StatusOK
		}

		// Only an admin changes the discovery settings of a check (spec
		// 2026-12-19-02), as on the REST surface.
		// Only an admin writes the organization's own knowledge (spec
		// 2026-12-11-11), as on the REST surface.
		isAdmin := h.hasOrgRole(ctx, orgSlug, models.MemberRoleAdmin, claims)
		ctx = checks.WithDiscoveryEditor(ctx, isAdmin)
		ctx = knowledge.WithOrgEditor(ctx, isAdmin)
	}

	result := toolFn(ctx, orgSlug, params.Arguments)
	resp := successResponse(req.ID, result)
	return &resp, http.StatusOK
}

func (h *Handler) cleanupLoop(ctx context.Context) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := time.Now()
			h.sessions.Range(func(key, value any) bool {
				sess, ok := value.(*session)
				if !ok {
					return true
				}
				if now.Sub(sess.lastUsed) > sessionTTL {
					h.sessions.Delete(key)
					slog.DebugContext(ctx, "MCP session expired", "sessionId", sess.id)
				}
				return true
			})
		}
	}
}

func writeJSON(writer http.ResponseWriter, status int, data any) error {
	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(status)
	return json.NewEncoder(writer).Encode(data)
}

// Argument extraction helpers.

func getStringArg(args map[string]any, key string) string {
	val, ok := args[key]
	if !ok {
		return ""
	}
	str, ok := val.(string)
	if !ok {
		return ""
	}
	return str
}

func getIntArg(args map[string]any, key string, defaultVal int) int {
	val, ok := args[key]
	if !ok {
		return defaultVal
	}
	switch num := val.(type) {
	case float64:
		return int(num)
	case int:
		return num
	default:
		return defaultVal
	}
}

func getBoolArg(args map[string]any, key string) *bool {
	val, ok := args[key]
	if !ok {
		return nil
	}
	boolVal, ok := val.(bool)
	if !ok {
		return nil
	}
	return &boolVal
}

func getStringSliceArg(args map[string]any, key string) []string {
	val, ok := args[key]
	if !ok {
		return nil
	}
	switch arr := val.(type) {
	case []any:
		result := make([]string, 0, len(arr))
		for _, item := range arr {
			if str, ok := item.(string); ok {
				result = append(result, str)
			}
		}
		return result
	case []string:
		return arr
	default:
		return nil
	}
}

func getMapArg(args map[string]any, key string) map[string]any {
	val, ok := args[key]
	if !ok {
		return nil
	}
	mapVal, ok := val.(map[string]any)
	if !ok {
		return nil
	}
	return mapVal
}

func getStringMapArg(args map[string]any, key string) map[string]string {
	mapVal := getMapArg(args, key)
	if mapVal == nil {
		return nil
	}
	result := make(map[string]string, len(mapVal))
	for k, v := range mapVal {
		if str, ok := v.(string); ok {
			result[k] = str
		}
	}
	return result
}

// ShareStatusPageMemo points the MCP surface's status-pages service at the HTTP
// server's view memo (spec 2026-09-22-09).
//
// This handler builds its own statuspages.Service — different config, different
// entitlements — and every statuspages.NewService starts with its own memo. Left
// alone, an MCP `update_status_page` would evict the MCP service's memo and the
// public page would keep serving the pre-edit body for up to the TTL, which from
// the outside looks exactly like the write not having landed.
//
// Called from app.Server route setup once the HTTP service exists; skipping it
// costs correctness, not safety, so a nil argument is simply ignored.
func (h *Handler) ShareStatusPageMemo(primary *statuspages.Service) {
	h.statusPagesSvc.SharePageMemo(primary)
}

// WireMaintenancePublication gives the MCP maintenance service the same
// subscriber notifier and page-view memo invalidator as the HTTP one, so a
// window saved over MCP with notifySubscribers mails the subscribers of its
// pages and evicts the stale public views, whatever the entry point (spec
// 2026-12-01-03). Either argument may be nil.
func (h *Handler) WireMaintenancePublication(
	notifier statusupdates.SubscriberNotifier, invalidator maintenancewindows.PageMemoInvalidator,
) {
	if notifier != nil {
		h.maintenanceSvc.SetSubscriberNotifier(notifier)
	}
	if invalidator != nil {
		h.maintenanceSvc.SetPageMemoInvalidator(invalidator)
	}
}
