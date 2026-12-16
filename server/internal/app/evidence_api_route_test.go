package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
)

// Evidence tokens and the evidence API (spec 2026-12-16-33).

// createPAT creates a PAT with the given JWT and returns the status, the
// error code and the token value.
func (e *membersRouteEnv) createPAT(jwt string, scopes []string) (int, base.ErrorCode, string) {
	e.t.Helper()

	body, err := json.Marshal(map[string]any{"name": "collector", "scopes": scopes})
	require.NoError(e.t, err)

	resp := e.do(http.MethodPost, "/api/v1/orgs/"+e.orgSlug+"/tokens", jwt, "application/json", bytes.NewReader(body))
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	require.NoError(e.t, err)

	var payload struct {
		Token string         `json:"token"`
		Code  base.ErrorCode `json:"code"`
	}

	require.NoError(e.t, json.Unmarshal(raw, &payload), string(raw))

	return resp.StatusCode, payload.Code, payload.Token
}

func (e *membersRouteEnv) evidenceToken() string {
	e.t.Helper()

	status, code, token := e.createPAT(e.jwts[models.MemberRoleAdmin], []string{auth.ScopeEvidenceRead})
	require.Equal(e.t, http.StatusCreated, status, code)

	return token
}

func (e *membersRouteEnv) getJSON(path, token string, out any) (int, base.ErrorCode, string) {
	e.t.Helper()

	resp := e.do(http.MethodGet, path, token, "", nil)
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	require.NoError(e.t, err)

	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Code base.ErrorCode `json:"code"`
		}

		_ = json.Unmarshal(raw, &failure)

		return resp.StatusCode, failure.Code, string(raw)
	}

	if out != nil {
		require.NoError(e.t, json.Unmarshal(raw, out), string(raw))
	}

	return resp.StatusCode, "", string(raw)
}

func TestEvidenceTokenCreation(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newMembersRouteEnv(t)

	// Admins and owners may create one; members and viewers may not.
	for _, role := range []models.MemberRole{models.MemberRoleAdmin, models.MemberRoleOwner} {
		status, code, token := env.createPAT(env.jwts[role], []string{auth.ScopeEvidenceRead})
		r.Equal(http.StatusCreated, status, "%s: %s", role, code)
		r.True(strings.HasPrefix(token, auth.PATTokenPrefix))
	}

	for _, role := range []models.MemberRole{models.MemberRoleUser, models.MemberRoleViewer} {
		status, code, _ := env.createPAT(env.jwts[role], []string{auth.ScopeEvidenceRead})
		r.Equal(http.StatusForbidden, status, role)
		r.Equal(base.ErrorCodeForbidden, code, role)
	}

	// Scopes are validated for every PAT.
	for _, scopes := range [][]string{{"evidence:read", "mcp"}, {"nope"}} {
		status, code, _ := env.createPAT(env.jwts[models.MemberRoleAdmin], scopes)
		r.Equal(http.StatusBadRequest, status, scopes)
		r.Equal(base.ErrorCodeValidationError, code, scopes)
	}

	// A plain PAT and an mcp:read PAT behave as before, for any member.
	for _, scopes := range [][]string{nil, {"mcp:read"}} {
		status, code, _ := env.createPAT(env.jwts[models.MemberRoleUser], scopes)
		r.Equal(http.StatusCreated, status, "%v: %s", scopes, code)
	}

	// The token list shows the scope.
	var list struct {
		Data []struct {
			Scopes []string `json:"scopes"`
		} `json:"data"`
	}

	status, _, raw := env.getJSON("/api/v1/orgs/"+env.orgSlug+"/tokens?type=pat", env.jwts[models.MemberRoleAdmin], &list)
	r.Equal(http.StatusOK, status, raw)
	r.Len(list.Data, 1)
	r.Equal([]string{auth.ScopeEvidenceRead}, list.Data[0].Scopes)

	// The creation event carries the scopes.
	events, err := env.server.dbService.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: env.orgUID,
		EventTypes:      []models.EventType{models.EventTypeAuthTokenCreated},
		Limit:           20,
	})
	r.NoError(err)

	found := false

	for _, event := range events {
		if strings.Contains(toJSON(t, event.Payload), `"scopes":["evidence:read"]`) {
			found = true
		}
	}

	r.True(found, "the creation event must carry the scopes")
}

// TestEvidenceAllowlistNamesRealRoutes: every entry of the allowlist is a
// registered route, so a renamed endpoint cannot silently stop working.
func TestEvidenceAllowlistNamesRealRoutes(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newMembersRouteEnv(t)

	registered := map[string]bool{}
	r.NoError(env.server.router.Walk(func(method, pattern string) error {
		registered[method+" "+pattern] = true

		return nil
	}))

	for _, entry := range auth.EvidenceAllowedRoutes() {
		r.Truef(registered[entry[0]+" "+entry[1]], "evidence allowlist entry %s %s is not a registered route",
			entry[0], entry[1])
	}
}

// evidenceOtherAuthRoutes authenticate outside RequireAuth: the MCP resource
// server refuses an evidence token itself (hasMCPAccess), the agent socket
// takes an agent key, not a user credential.
//
//nolint:gochecknoglobals // Effectively a constant table.
var evidenceOtherAuthRoutes = map[string]bool{
	"GET /api/v1/agent/ws": true,
	"POST /api/v1/mcp":     true,
	"DELETE /api/v1/mcp":   true,
}

// TestEvidenceTokenThroughTheRouteTable walks the REAL route table: an
// evidence token gets 200 on each allowlisted route, 403
// EVIDENCE_TOKEN_FORBIDDEN on every other authenticated route and on every
// non-GET method, and nothing more than an anonymous caller on public routes.
func TestEvidenceTokenThroughTheRouteTable(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := seedPack(t)
	token := env.evidenceToken()

	allowed := map[string]bool{}
	for _, entry := range auth.EvidenceAllowedRoutes() {
		allowed[entry[0]+" "+entry[1]] = true
	}

	period := "?" + url.Values{
		"from": {env.from.Format(time.RFC3339)}, "to": {time.Now().UTC().Format(time.RFC3339)}, "format": {"csv"},
		"since": {env.from.Format(time.RFC3339)},
	}.Encode()

	type route struct{ method, pattern string }

	var routes []route

	r.NoError(env.server.router.Walk(func(method, pattern string) error {
		if method == http.MethodHead || method == http.MethodOptions || !strings.HasPrefix(pattern, "/api/v1/") {
			return nil
		}

		routes = append(routes, route{method, pattern})

		return nil
	}))

	r.Greater(len(routes), 200, "the route table looks implausibly small")

	allowedSeen, refused, public := 0, 0, 0

	for _, rt := range routes {
		key := rt.method + " " + rt.pattern
		path, _ := concreteURLForPattern(rt.pattern, env.orgSlug)

		if allowed[key] {
			resp := env.do(rt.method, path+period, token, "", nil)
			r.Equalf(http.StatusOK, resp.StatusCode, "%s must answer an evidence token", key)
			_ = resp.Body.Close()

			allowedSeen++

			continue
		}

		anonStatus, anonCode := env.probe(rt.method, path, "")
		status, code := env.probe(rt.method, path, token)

		switch {
		case evidenceOtherAuthRoutes[key]:
			r.GreaterOrEqualf(status, http.StatusBadRequest, "%s: %d %s", key, status, code)
		case anonStatus == http.StatusUnauthorized && anonCode == string(base.ErrorCodeNoToken):
			if status != http.StatusForbidden || code != string(base.ErrorCodeEvidenceTokenForbidden) {
				t.Errorf("%s: want 403 %s, got %d %s", key, base.ErrorCodeEvidenceTokenForbidden, status, code)
			}

			refused++
		default:
			// A public route: the token must not turn a refusal into a success.
			if status < http.StatusBadRequest && anonStatus >= http.StatusBadRequest {
				t.Errorf("%s: an evidence token gets %d where an anonymous caller gets %d", key, status, anonStatus)
			}

			public++
		}
	}

	r.Equal(len(allowed), allowedSeen)
	r.Greater(refused, 200)
	t.Logf("evidence token: %d allowed, %d refused, %d public", allowedSeen, refused, public)

	// Non-GET methods on the allowlisted paths.
	for _, entry := range auth.EvidenceAllowedRoutes() {
		path, _ := concreteURLForPattern(entry[1], env.orgSlug)

		for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			status, code := env.probe(method, path, token)
			if status == http.StatusMethodNotAllowed || status == http.StatusNotFound {
				continue // no such route: nothing to reach
			}

			r.Equalf(http.StatusForbidden, status, "%s %s", method, entry[1])
			r.Equalf(string(base.ErrorCodeEvidenceTokenForbidden), code, "%s %s", method, entry[1])
		}
	}
}

func (e *membersRouteEnv) probe(method, path, token string) (int, string) {
	e.t.Helper()

	resp := e.do(method, path, token, "application/json", strings.NewReader("{}"))
	defer func() { _ = resp.Body.Close() }()

	var body struct {
		Code string `json:"code"`
	}

	_ = json.NewDecoder(resp.Body).Decode(&body)

	return resp.StatusCode, body.Code
}

// TestEvidenceTokenFollowsItsOwnersRole: demoted, the admin's token answers
// 403 on the allowlisted routes; the MCP endpoint refuses it, and an mcp:read
// PAT is still refused on the evidence routes.
func TestEvidenceTokenFollowsItsOwnersRole(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := newMembersRouteEnv(t)
	token := env.evidenceToken()
	index := "/api/v1/orgs/" + env.orgSlug + "/evidence"

	status, _, raw := env.getJSON(index, token, nil)
	r.Equal(http.StatusOK, status, raw)

	// The MCP endpoint is not for it.
	resp := env.do(http.MethodPost, "/api/v1/mcp", token, "application/json",
		strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	r.Contains([]int{http.StatusUnauthorized, http.StatusForbidden}, resp.StatusCode)
	_ = resp.Body.Close()

	// An mcp:read PAT does not read the evidence API.
	_, _, mcpToken := env.createPAT(env.jwts[models.MemberRoleAdmin], []string{"mcp:read"})
	status, code, _ := env.getJSON(index, mcpToken, nil)
	r.Equal(http.StatusUnauthorized, status)
	r.Equal(base.ErrorCodeInvalidToken, code)

	// Members and viewers are refused, with a session too.
	for _, role := range []models.MemberRole{models.MemberRoleUser, models.MemberRoleViewer} {
		status, code, _ = env.getJSON(index+"/inventory", env.jwts[role], nil)
		r.Equal(http.StatusForbidden, status, role)
		r.Equal(base.ErrorCodeForbidden, code, role)
	}

	// Demote the admin.
	member, err := env.server.dbService.GetOrganizationMember(t.Context(), env.uids[models.MemberRoleAdmin])
	r.NoError(err)

	role := models.MemberRoleUser
	r.NoError(env.server.dbService.UpdateOrganizationMember(t.Context(), member.UID,
		models.OrganizationMemberUpdate{Role: &role}))

	for _, entry := range auth.EvidenceAllowedRoutes() {
		path, _ := concreteURLForPattern(entry[1], env.orgSlug)
		status, code, _ = env.getJSON(path+"?from=2026-01-01&to=2026-02-01&format=csv", token, nil)
		r.Equalf(http.StatusForbidden, status, "%s after demotion", entry[1])
		r.Equal(base.ErrorCodeForbidden, code)
	}
}

type inventoryJSON struct {
	Data []struct {
		UID              string   `json:"uid"`
		Name             string   `json:"name"`
		Type             string   `json:"type"`
		Target           string   `json:"target"`
		IntervalSeconds  int64    `json:"intervalSeconds"`
		Regions          []string `json:"regions"`
		Labels           []struct{ Key, Value string }
		Enabled          bool     `json:"enabled"`
		EscalationPolicy string   `json:"escalationPolicy"`
		Channels         []string `json:"channels"`
		Routing          string   `json:"routing"`
		PolicySource     string   `json:"policySource"`
	} `json:"data"`
}

type incidentsJSON struct {
	Data []struct {
		UID                      string     `json:"uid"`
		Number                   int64      `json:"number"`
		CheckUID                 string     `json:"checkUid"`
		Check                    string     `json:"check"`
		Severity                 string     `json:"severity"`
		State                    string     `json:"state"`
		OpenedAt                 time.Time  `json:"openedAt"`
		AcknowledgedAt           *time.Time `json:"acknowledgedAt"`
		AcknowledgedBy           string     `json:"acknowledgedBy"`
		ResolvedAt               *time.Time `json:"resolvedAt"`
		ResolvedBy               string     `json:"resolvedBy"`
		DurationSeconds          *int64     `json:"durationSeconds"`
		TimeToAcknowledgeSeconds *int64     `json:"timeToAcknowledgeSeconds"`
		TimeToResolveSeconds     *int64     `json:"timeToResolveSeconds"`
		HasPostmortem            bool       `json:"hasPostmortem"`
	} `json:"data"`
	Summary struct {
		IncidentCount     int `json:"incidentCount"`
		TimeToAcknowledge struct {
			MedianSeconds *int64 `json:"medianSeconds"`
		} `json:"timeToAcknowledge"`
	} `json:"summary"`
	Pagination struct {
		Cursor string `json:"cursor"`
		Size   int    `json:"size"`
	} `json:"pagination"`
	Period struct {
		Timezone string `json:"timezone"`
	} `json:"period"`
}

type changesJSON struct {
	Data []struct {
		Kind     string     `json:"kind"`
		Time     time.Time  `json:"time"`
		End      *time.Time `json:"end"`
		CheckUID string     `json:"checkUid"`
		Check    string     `json:"check"`
		Version  *int       `json:"version"`
		Origin   string     `json:"origin"`
		Status   string     `json:"status"`
		Actor    string     `json:"actor"`
		Scope    string     `json:"scope"`
		Title    string     `json:"title"`
	} `json:"data"`
}

func stamp(value *time.Time) string {
	if value == nil {
		return ""
	}

	return value.UTC().Format(time.RFC3339)
}

func optInt(value *int64) string {
	if value == nil {
		return ""
	}

	return strconv.FormatInt(*value, 10)
}

// TestEvidenceAPIAgreesWithThePack: for the same period, the CSV rows of the
// pack and the JSON rows of the API are the same, field by field.
func TestEvidenceAPIAgreesWithThePack(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := seedPack(t)
	// A fixed end in the past, so neither call clamps it to its own clock.
	env.to = time.Now().UTC().Truncate(time.Second)
	files := env.download(t)
	token := env.evidenceToken()

	query := "?" + url.Values{"from": {env.from.Format(time.RFC3339)}, "to": {env.to.Format(time.RFC3339)}}.Encode()
	base := "/api/v1/orgs/" + env.orgSlug + "/evidence"

	// Inventory.
	var inventory inventoryJSON

	status, _, raw := env.getJSON(base+"/inventory", token, &inventory)
	r.Equal(http.StatusOK, status, raw)

	rows := csvOf(t, files["inventory.csv"])
	r.Len(inventory.Data, len(rows)-1)

	for i, item := range inventory.Data {
		labels := make([]string, 0, len(item.Labels))
		for _, label := range item.Labels {
			labels = append(labels, label.Key+":"+label.Value)
		}

		interval, err := time.ParseDuration(rows[i+1][4])
		r.NoError(err)

		r.Equal([]string{
			item.UID, item.Name, item.Type, item.Target, rows[i+1][4], strings.Join(item.Regions, ";"),
			strings.Join(labels, ";"), strconv.FormatBool(item.Enabled), item.EscalationPolicy,
			strings.Join(item.Channels, ";"),
		}, rows[i+1])
		r.Equal(int64(interval.Seconds()), item.IntervalSeconds)
		if item.Enabled {
			r.NotEmpty(item.Routing, "the routing of each enabled check comes from the coverage")
		}
	}

	// Incidents.
	var incidents incidentsJSON

	status, _, raw = env.getJSON(base+"/incidents"+query, token, &incidents)
	r.Equal(http.StatusOK, status, raw)

	rows = csvOf(t, files["incidents.csv"])
	r.Len(incidents.Data, len(rows)-1)
	r.Equal(1, incidents.Summary.IncidentCount)
	r.NotNil(incidents.Summary.TimeToAcknowledge.MedianSeconds)
	r.Equal(int64(3600), *incidents.Summary.TimeToAcknowledge.MedianSeconds)
	r.Equal("UTC", incidents.Period.Timezone)
	r.Empty(incidents.Pagination.Cursor)

	for i, item := range incidents.Data {
		r.Equal([]string{
			item.UID, strconv.FormatInt(item.Number, 10), item.CheckUID, item.Check, item.Severity, item.State,
			stamp(&item.OpenedAt), stamp(item.AcknowledgedAt), item.AcknowledgedBy, stamp(item.ResolvedAt),
			item.ResolvedBy, optInt(item.DurationSeconds), optInt(item.TimeToAcknowledgeSeconds),
			optInt(item.TimeToResolveSeconds), strconv.FormatBool(item.HasPostmortem),
		}, rows[i+1])
	}

	// Changes.
	var changes changesJSON

	status, _, raw = env.getJSON(base+"/changes"+query, token, &changes)
	r.Equal(http.StatusOK, status, raw)

	rows = csvOf(t, files["changes.csv"])
	r.Len(changes.Data, len(rows)-1)
	r.Greater(len(changes.Data), 1)

	for i, item := range changes.Data {
		version := ""
		if item.Version != nil {
			version = strconv.Itoa(*item.Version)
		}

		r.Equal([]string{
			item.Kind, stamp(&item.Time), stamp(item.End), item.CheckUID, item.Check, version, item.Origin,
			item.Status, item.Actor, item.Scope, item.Title,
		}, rows[i+1])
	}
}

// TestEvidenceAPIContent covers the index, availability, pagination, the
// tokens list, validation, the redaction and the absence of audit events.
func TestEvidenceAPIContent(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env := seedPack(t)
	ctx := t.Context()

	// The target of the spec: userinfo dropped, query value replaced.
	acme := models.NewCheck(env.orgUID, "acme-target", "http")
	acme.Config = models.JSONMap{"url": "https://user:pass@acme.com/?token=abc", "headers": map[string]any{
		"Authorization": "Bearer " + packSecretToken,
	}}
	r.NoError(env.server.dbService.CreateCheck(ctx, acme))

	// Probes and an objective, so the availability tables carry figures.
	for i := range 4 {
		status := models.ResultStatusUp
		if i == 0 {
			status = models.ResultStatusDown
		}

		result := models.NewResult(env.orgUID, acme.UID, status, 12)
		result.PeriodStart = time.Now().Add(-time.Duration(i+1) * time.Hour)
		r.NoError(env.server.dbService.CreateResult(ctx, result))
	}

	objective := models.NewSLO(env.orgUID, "Acme API", "acme-api", 99.9)
	objective.CheckUID = &acme.UID
	r.NoError(env.server.dbService.CreateSLO(ctx, objective))

	token := env.evidenceToken()
	base := "/api/v1/orgs/" + env.orgSlug + "/evidence"
	query := "?" + url.Values{
		"from": {env.from.Format(time.RFC3339)}, "to": {time.Now().UTC().Format(time.RFC3339)},
	}.Encode()

	eventsBefore, err := env.server.dbService.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: env.orgUID, Limit: 1000,
	})
	r.NoError(err)

	// Index.
	var index struct {
		Organization struct {
			Slug string `json:"slug"`
		} `json:"organization"`
		Resources []struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		} `json:"resources"`
		AuditRetention struct {
			Days   int    `json:"days"`
			Source string `json:"source"`
		} `json:"auditRetention"`
		SolidpingVersion string `json:"solidpingVersion"`
	}

	status, _, raw := env.getJSON(base, token, &index)
	r.Equal(http.StatusOK, status, raw)
	r.Equal(env.orgSlug, index.Organization.Slug)
	r.Len(index.Resources, 9)
	r.Equal("/api/v1/orgs/"+env.orgSlug+"/evidence/inventory", index.Resources[0].URL)
	r.NotEmpty(index.AuditRetention.Source)
	r.NotEmpty(index.SolidpingVersion)

	// Inventory: the sanitized target, never the configuration.
	var inventory inventoryJSON

	status, _, raw = env.getJSON(base+"/inventory", token, &inventory)
	r.Equal(http.StatusOK, status, raw)

	targets := map[string]string{}
	for _, item := range inventory.Data {
		targets[item.UID] = item.Target
	}

	r.Equal("https://acme.com/?token=REDACTED", targets[acme.UID])

	// Availability: both checks, the period.
	var availability struct {
		Data []struct {
			UID                 string   `json:"uid"`
			Name                string   `json:"name"`
			HasData             bool     `json:"hasData"`
			AvailabilityPercent *float64 `json:"availabilityPercent"`
		} `json:"data"`
		SLOs []struct {
			UID           string  `json:"uid"`
			Name          string  `json:"name"`
			TargetPercent float64 `json:"targetPercent"`
		} `json:"slos"`
	}

	status, _, raw = env.getJSON(base+"/availability"+query, token, &availability)
	r.Equal(http.StatusOK, status, raw)
	r.NotEmpty(availability.Data)

	measured := false

	for _, row := range availability.Data {
		r.NotEmpty(row.UID)

		if row.UID == acme.UID {
			r.True(row.HasData, raw)
			r.NotNil(row.AvailabilityPercent)
			r.InDelta(75.0, *row.AvailabilityPercent, 0.01)

			measured = true
		}
	}

	r.True(measured, raw)
	r.Len(availability.SLOs, 1)
	r.Equal("Acme API", availability.SLOs[0].Name)
	r.InDelta(99.9, availability.SLOs[0].TargetPercent, 0.001)
	r.NotEmpty(availability.SLOs[0].UID)

	// No response of any evidence route carries a secret or the configuration.
	for _, path := range []string{"", "/inventory", "/incidents" + query, "/changes" + query, "/availability" + query} {
		_, _, body := env.getJSON(base+path, token, nil)
		for _, secret := range []string{
			packSecretPassword, packSecretToken, packSecretPrivate, packSecretSealed, "user:pass", "token=abc",
		} {
			r.NotContains(body, secret, path)
		}

		r.NotContains(body, `"config"`, path)
	}

	// Reading recorded nothing.
	eventsAfter, err := env.server.dbService.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: env.orgUID, Limit: 1000,
	})
	r.NoError(err)
	r.Len(eventsAfter, len(eventsBefore), "reading the evidence API records no event")

	// Incidents: a second one, then one per page.
	second := models.NewIncident(env.orgUID, acme.UID, time.Now().Add(-30*time.Minute), "Second")
	r.NoError(env.server.dbService.CreateIncident(ctx, second))

	var page incidentsJSON

	status, _, raw = env.getJSON(base+"/incidents"+query+"&limit=1", token, &page)
	r.Equal(http.StatusOK, status, raw)
	r.Len(page.Data, 1)
	r.Equal(2, page.Summary.IncidentCount, "the summary covers the period, not the page")
	r.NotEmpty(page.Pagination.Cursor)

	var next incidentsJSON

	status, _, raw = env.getJSON(base+"/incidents"+query+"&limit=1&cursor="+page.Pagination.Cursor, token, &next)
	r.Equal(http.StatusOK, status, raw)
	r.Len(next.Data, 1)
	r.Equal(second.UID, next.Data[0].UID)
	r.Empty(next.Pagination.Cursor)

	// Validation.
	for name, path := range map[string]string{
		"bad cursor":    "/incidents" + query + "&cursor=nope",
		"bad limit":     "/incidents" + query + "&limit=zero",
		"no period":     "/incidents",
		"bad changes":   "/changes?from=2026-02-01&to=2026-01-01",
		"bad timezone":  "/availability" + query + "&timezone=Mars/Base",
		"no avail from": "/availability",
	} {
		gotStatus, code, _ := env.getJSON(base+path, token, nil)
		r.Equal(http.StatusBadRequest, gotStatus, name)
		r.Equal("VALIDATION_ERROR", string(code), name)
	}

	// The organization's evidence tokens: admin-only, not for the token itself.
	var tokens struct {
		Data []struct {
			UID        string `json:"uid"`
			Name       string `json:"name"`
			OwnerEmail string `json:"ownerEmail"`
		} `json:"data"`
	}

	_, _, plain := env.createPAT(env.jwts[models.MemberRoleAdmin], nil)
	r.NotEmpty(plain)

	status, _, raw = env.getJSON(base+"/tokens", env.jwts[models.MemberRoleOwner], &tokens)
	r.Equal(http.StatusOK, status, raw)
	r.Len(tokens.Data, 1)
	r.Equal("collector", tokens.Data[0].Name)
	r.Equal("admin@members-route.example", tokens.Data[0].OwnerEmail)
	r.NotContains(raw, token)

	status, code, _ := env.getJSON(base+"/tokens", token, nil)
	r.Equal(http.StatusForbidden, status)
	r.Equal("EVIDENCE_TOKEN_FORBIDDEN", string(code))

	status, _, _ = env.getJSON(base+"/tokens", env.jwts[models.MemberRoleUser], nil)
	r.Equal(http.StatusForbidden, status)
}
