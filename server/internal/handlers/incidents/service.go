// Package incidents provides incident management functionality.
package incidents

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkfilter"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/attachments"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
	"github.com/fclairamb/solidping/server/internal/maintenance"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/realtime"
	"github.com/fclairamb/solidping/server/internal/regionquorum"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

// Service errors.
var (
	ErrOrganizationNotFound = errors.New("organization not found")
	ErrIncidentNotFound     = models.ErrIncidentNotFound
	ErrSnoozeUntilInPast    = errors.New("snooze 'until' must be in the future")
	ErrSnoozeTooLong        = errors.New("snooze cannot exceed 7 days")
	ErrSnoozeMissingDur     = errors.New("snooze requires either 'until' or 'duration'")
	ErrSnoozeInvalidDur     = errors.New("snooze duration is not a valid Go duration")
	ErrCommentEmpty         = errors.New("comment text must not be empty")
	ErrCommentTooLong       = errors.New("comment text exceeds the maximum length")
	// ErrNotOrgMember: the linked chat's user has no live, joined membership
	// in the org (removed, never joined, or the account is gone).
	ErrNotOrgMember = errors.New("user is not a member of the organization")
	// ErrRoleReadOnly: the user's role in the org is below `user`, the write
	// floor every incident write enforces on the web side.
	ErrRoleReadOnly = errors.New("user role is read-only in the organization")
)

// MaxCommentLength caps the size of a single incident comment body. Comments
// are free-text operator notes, not documents — 4 KB is generous while
// bounding the row size of the append-only events table.
const MaxCommentLength = 4096

// Comment source values recorded in the event payload.
const (
	// CommentSourceWeb marks a comment authored from the dashboard.
	CommentSourceWeb = "web"
	// CommentSourceSlack marks a comment ingested from a Slack thread reply.
	CommentSourceSlack = "slack"
	// CommentSourceTelegram marks a comment posted with the Telegram bot's
	// /comment command. Unlike Slack, the author is a verified linked contact,
	// so the comment is attributed to their SolidPing user via ActorUID.
	CommentSourceTelegram = "telegram"
	// CommentSourceDiscord marks a comment ingested from a Discord thread
	// reply or posted with the bot's `comment` command. Like Slack (and unlike
	// Telegram) the author usually has no SolidPing user, so attribution lives
	// on the payload and ActorUID stays empty.
	CommentSourceDiscord = "discord"
	// CommentSourceA2A marks a reply of an AI agent reached over A2A (spec
	// 2026-10-18-02). The author is the integration, never a user.
	CommentSourceA2A = "a2a"
)

// a2aAuthorPrefix labels a comment authored by an AI agent integration.
const a2aAuthorPrefix = "AI agent (A2A): "

// Comment event payload keys. camelCase to match the wire shape the dashboard
// reads straight off the event payload (unlike the snake_case lifecycle keys
// above, which predate this convention and are not surfaced verbatim).
const (
	payloadKeyCommentText   = "text"
	payloadKeyCommentSource = "source"
	payloadKeySlackUserID   = "slackUserId"
	payloadKeySlackUserName = "slackUserName"
	payloadKeySlackTeamID   = "slackTeamId"
	payloadKeySlackTs       = "slackTs"
	payloadKeyTelegramChat  = "telegramChatId"
	payloadKeyCommentAuthor = "authorName"
	payloadKeyDiscordUserID = "discordUserId"
	payloadKeyDiscordUser   = "discordUserName"
	payloadKeyDiscordGuild  = "discordGuildId"
	payloadKeyDiscordMsgID  = "discordMessageId"
	payloadKeyIntegration   = "integrationUid"
)

// MaxSnoozeDuration caps how long an operator can silence an incident in a
// single call. Beyond a week the request is almost certainly a mistake — for
// genuinely long-term silencing, use a maintenance window or resolve the
// incident manually.
const MaxSnoozeDuration = 7 * 24 * time.Hour

// payloadKeyVia identifies the channel an incident action came from in the
// event payload (web | slack | email | manual | auto). Centralizing the key
// avoids drift across events.
const payloadKeyVia = "via"

// payloadKeyActorUID is the payload key emitEvent reads when a caller wants
// the resulting event row attributed to a specific user instead of the
// default system actor. Used by the manual resolve / ack / snooze paths.
const payloadKeyActorUID = "actor_uid"

// payloadKeyActorUIDCamel is the camelCase actor key of the events whose
// payload is camelCase throughout (incident.targets_changed, spec
// 2026-12-07-01). emitEvent reads either key.
const payloadKeyActorUIDCamel = "actorUid"

// viaWeb identifies an action taken from the dashboard.
const viaWeb = "web"

// JSON event metadata keys.
const (
	keyCheckUID                   = "check_uid"
	keyCheckSlug                  = "check_slug"
	keyCheckName                  = "check_name"
	keyStartedAt                  = "started_at"
	keyResultUID                  = "result_uid"
	keyResolvedAt                 = "resolved_at"
	keyDurationSeconds            = "duration_seconds"
	keyTotalFailures              = "total_failures"
	keyFailureCount               = "failure_count"
	keyEscalationThreshold        = "escalation_threshold"
	keyRelapseCount               = "relapse_count"
	keyEffectiveRecoveryThreshold = "effective_recovery_threshold"
	keyParentIncidentUID          = "parent_incident_uid"
	keyParentCheckUID             = "parent_check_uid"
	keyRollupDepth                = "rollup_depth"
	// keyResolutionType names HOW an incident closed (auto | manual | expired |
	// escalated | disabled) in the resolved event's payload. A shared constant because
	// three separate resolve paths write it — the check state machine, the burn
	// evaluator and the degraded evaluator — and a typo in one of them would
	// silently drop the field from that path's notifications only.
	keyResolutionType = "resolution_type"
)

// AttachmentStore is the attachment side of the incident lifecycle (spec
// 2026-08-21-01). Like PublicationHook it is a deliberately small interface so
// this package never imports the files/attachment services — the dependency
// runs the other way, and the incident state machine must not be able to fail
// because a screenshot could not be written.
//
// Every call is best-effort at the call site: a missing screenshot is a
// papercut, a missing incident is an outage nobody is paged for.
type AttachmentStore interface {
	// PutIncidentScreenshot stores (replacing any previous one) the image
	// capture that is this incident's current onset evidence.
	PutIncidentScreenshot(
		ctx context.Context, orgUID, incidentUID string, image []byte, details models.JSONMap,
	) (string, error)
	// PutCheckScreenshot stores a check-scoped capture (spec 2026-09-25-34): a
	// failing run that opened no incident, or a "Capture now" run. The store
	// keeps the check's last five and retires the oldest.
	PutCheckScreenshot(
		ctx context.Context, orgUID, checkUID string, image []byte, details models.JSONMap,
	) (string, error)
	// DeleteIncidentAttachments soft-deletes everything attached to the
	// incident and reports how many rows changed.
	DeleteIncidentAttachments(ctx context.Context, orgUID, incidentUID string) (int, error)
	// DeleteIncidentAttachment soft-deletes ONE kind of attachment on the
	// incident, so retiring the stale screenshot cannot take the path capture
	// with it (or the other way round).
	DeleteIncidentAttachment(ctx context.Context, orgUID, incidentUID, kind string) (int, error)
	// ListIncidentAttachments renders the incident's live attachments for the
	// API, signed download URLs included.
	ListIncidentAttachments(ctx context.Context, orgUID, incidentUID string) ([]attachments.Response, error)
}

// AgentUploadRequester is the deported-agent side of onset evidence (spec
// 2026-08-21-05).
//
// A deported agent cannot put an image on its JSON control channel, so its result
// frame carries only a marker naming a capture it holds. When that result opens
// or reopens an incident — and ONLY then — this asks the agent to upload the
// bytes to POST /api/v1/agent/attachments under a topic THIS package generates
// from the incident it just wrote.
//
// Same shape and same posture as PublicationHook: one small method, returning
// nothing, so there is no failure the incident state machine could observe. The
// implementation (agentws) drops the request when no live connection is
// registered; the capture is then simply lost and the incident opens exactly as
// it does today.
type AgentUploadRequester interface {
	// RequestScreenshotUpload asks the agent behind workerUID for the capture
	// named by captureID, to be POSTed under topic.
	RequestScreenshotUpload(ctx context.Context, workerUID, captureID, topic string)
}

// TraceRequest is what the incident pipeline hands to the path-trace
// dispatcher: everything needed to run (or route) one capture, and nothing the
// dispatcher would otherwise have to query back for.
//
// Topic is SERVER-GENERATED here, from the incident row this package just
// wrote — same rule as the screenshot upload request, and for the same reason:
// a topic is a storage key and an authorization subject.
type TraceRequest struct {
	OrgUID      string
	IncidentUID string
	CheckUID    string
	// WorkerUID names the worker that produced the failing result. It is how
	// the dispatcher decides WHERE to trace from: a capture run on the wrong
	// host describes a route the probe never took.
	WorkerUID string
	// Region is the probing region, taken from the PERSISTED result row rather
	// than from anything a deported agent said about itself.
	Region string
	// Trigger is TriggerIncidentOpen or TriggerIncidentReopen.
	Trigger string
	// Topic is the attachment topic to write the capture under.
	Topic string
	// Failure is the checker's network-reachability marker: the class, and the
	// exact address and port the failing probe dialed.
	Failure checkerdef.NetworkFailure
}

// TraceRequester is the path-diagnostics side of the incident lifecycle (spec
// 2026-08-21-10).
//
// Same shape and same posture as AttachmentStore and AgentUploadRequester: one
// small method returning NOTHING, so the incident state machine has no failure
// to observe. The implementation runs the trace asynchronously — the failing
// result is already reported and the incident already open by the time it
// starts, which is the spec's "best-effort and asynchronous" requirement
// expressed as a call-site property rather than as a promise.
type TraceRequester interface {
	// RequestTrace starts (or routes) one path capture. Never blocks on the
	// trace itself.
	RequestTrace(ctx context.Context, req *TraceRequest)
}

// PublicationHook is the status-page publication side of the incident
// lifecycle (spec 2026-08-19-08). It is an interface, and deliberately a small
// one, so this package never imports the publication service — the dependency
// runs the other way, and the incident state machine must not be able to fail
// because a status page could not be updated.
//
// Every method is best-effort and returns nothing: a missed announcement is a
// papercut, a missed incident is an outage nobody is paged for.
type PublicationHook interface {
	// OnIncidentOpened resolves the auto-publish policy and schedules (or
	// performs) publication.
	OnIncidentOpened(ctx context.Context, incident *models.Incident)
	// OnIncidentResolved applies the page's auto-resolve policy.
	OnIncidentResolved(ctx context.Context, incident *models.Incident)
	// OnIncidentReopened reopens the SAME publication on a relapse rather than
	// minting a second public entry.
	OnIncidentReopened(ctx context.Context, incident *models.Incident)
	// OnIncidentCheckDeleted closes the publications of an incident its
	// check's deletion resolved, whatever the page's auto_resolve policy says:
	// a deleted check never recovers (spec 2026-11-05-05).
	OnIncidentCheckDeleted(ctx context.Context, incident *models.Incident)
}

// Service provides incident management functionality.
type Service struct {
	db      db.Service
	jobsSvc jobsvc.Service
	clock   clock.Clock

	// insightsPageSize and insightsMaxLoaded override the insights loader's
	// defaults when positive (tests).
	insightsPageSize, insightsMaxLoaded int

	// publications is the status-page publication hook. Nil-safe: every call
	// site goes through the publish* helpers below, which no-op when unset
	// (status pages disabled, tests).
	publications PublicationHook

	// rt publishes org-scoped live dashboard hints: `results` (coalesced) on
	// every processed result, `checks` (immediate) on a visible status
	// transition, `incidents`+`events` (immediate) alongside event writes.
	// Nil-safe — a nil publisher no-ops (realtime disabled, tests).
	rt *realtime.Publisher

	// attachmentStore persists incident attachments (today: the browser
	// screenshot of the onset). Nil-safe: every call goes through the
	// attach*/reap* helpers below, which no-op when unset (tests, or a
	// deployment with file storage disabled).
	attachmentStore AttachmentStore

	// agentUploads asks a deported agent for a capture it advertised but could
	// not send. Nil-safe: the call goes through requestAgentScreenshot, which
	// no-ops when unset (the in-process worker path, tests, or any deployment
	// with no agent transport).
	agentUploads AgentUploadRequester

	// traces asks for the MTR-style path capture when a check goes down on a
	// network-reachability failure. Nil-safe: the call goes through
	// requestTraceroute, which no-ops when unset (tests, or a deployment with
	// file storage disabled).
	traces TraceRequester

	// defaultCheckTimeout is the resolved global per-check execution ceiling
	// (config `scheduling.check_timeout_ms`, default 15s). It is the fallback
	// term in the confirmation-hold cap for an ancestor that left `timeout`
	// unset — see hardAncestorGatesConfirmation. Seeded to
	// DefaultCheckTimeoutFallback so every construction path (tests, the
	// heartbeat/email ingest services) behaves like the shipped default even
	// when nobody calls SetDefaultCheckTimeout.
	defaultCheckTimeout time.Duration

	// maintenance resolves "is this check in an active maintenance window?".
	// Shared with the result-ingest paths (spec 2026-08-20-01) so an incident
	// suppressed as maintenance and a result tagged as maintenance can never
	// disagree — they read the same instance and therefore the same cache.
	maintenance *maintenance.Resolver
}

// DefaultCheckTimeoutFallback mirrors the shipped default of
// `scheduling.check_timeout_ms` (15s, config.go). It is what the
// confirmation-hold cap uses when the server's real configured value was
// never plumbed in — a deployment that lowers the ceiling calls
// SetDefaultCheckTimeout, and one that does not gets exactly the documented
// default rather than a zero-length hold.
const DefaultCheckTimeoutFallback = 15 * time.Second

// NewService creates a new incident service. rt may be nil (realtime
// disabled): every publish through it is a nil-safe no-op.
func NewService(dbService db.Service, jobsSvc jobsvc.Service, clk clock.Clock, rt *realtime.Publisher) *Service {
	return &Service{
		db:                  dbService,
		jobsSvc:             jobsSvc,
		clock:               clk,
		rt:                  rt,
		defaultCheckTimeout: DefaultCheckTimeoutFallback,
		maintenance:         maintenance.NewResolver(dbService, clk),
	}
}

// SetDefaultCheckTimeout plumbs the server's resolved
// `scheduling.check_timeout_ms` into the confirmation-hold cap. Optional and
// ignored for non-positive values: the constructor already seeds the shipped
// 15s default.
func (s *Service) SetDefaultCheckTimeout(timeout time.Duration) {
	if timeout <= 0 {
		return
	}

	s.defaultCheckTimeout = timeout
}

// DefaultCheckTimeout reports the resolved per-check execution ceiling this
// service uses as the fallback term of the confirmation-hold cap. Exported so
// wiring tests on the ingest paths (heartbeat, email-check, MCP) can assert
// they plumbed the operator-configured value instead of silently inheriting
// DefaultCheckTimeoutFallback.
func (s *Service) DefaultCheckTimeout() time.Duration {
	return s.defaultCheckTimeout
}

// SetPublicationHook wires the status-page publication side. Optional.
func (s *Service) SetPublicationHook(hook PublicationHook) {
	s.publications = hook
}

// SetAttachmentStore wires the attachment side. Optional.
func (s *Service) SetAttachmentStore(store AttachmentStore) {
	s.attachmentStore = store
}

// SetAgentUploadRequester wires the deported-agent upload-request side.
// Optional.
func (s *Service) SetAgentUploadRequester(requester AgentUploadRequester) {
	s.agentUploads = requester
}

// SetTraceRequester wires the path-diagnostics side. Optional.
func (s *Service) SetTraceRequester(requester TraceRequester) {
	s.traces = requester
}

// requestTraceroute asks for a path capture for the incident this result just
// opened or reopened (spec 2026-08-21-10).
//
// THREE GATES, IN THIS ORDER, AND EACH ONE MATTERS:
//
//  1. TRANSITIONS ONLY. Like persistScreenshot, this is reached from
//     createIncident and reopenIncident and nowhere else. A check that flaps
//     every 30 s produces one trace per outage, not 2,880 a day.
//  2. NETWORK-REACHABILITY FAILURES ONLY. No marker, no trace. An HTTP 500, a
//     keyword mismatch or an expiring certificate never carries one (the
//     checker sets it at transport-error sites only), so the "do not trace
//     application failures" rule is a property of where the field is written
//     rather than of a condition here that could rot.
//  3. OPT-IN. The check's own answer wins; nil defers to the org.
//
// A marker with no address is dropped rather than re-resolved: tracing a
// freshly resolved name could point at a different machine than the one that
// actually failed, and a confidently wrong path is worse than none.
func (s *Service) requestTraceroute(
	ctx context.Context, check *models.Check, incident *models.Incident,
	result *models.Result, trigger string,
) {
	if s.traces == nil || result == nil || result.Diagnostics == nil {
		return
	}

	failure := result.Diagnostics.NetworkFailure
	if failure == nil || failure.Address == "" {
		return
	}

	if !s.tracerouteEnabled(ctx, check) {
		return
	}

	req := &TraceRequest{
		OrgUID:      check.OrganizationUID,
		IncidentUID: incident.UID,
		CheckUID:    check.UID,
		Trigger:     trigger,
		Topic:       attachments.IncidentTracerouteTopic(incident.UID),
		Failure:     *failure,
	}

	if result.WorkerUID != nil {
		req.WorkerUID = *result.WorkerUID
	}

	if result.Region != nil {
		req.Region = *result.Region
	}

	s.traces.RequestTrace(ctx, req)
}

// dropStaleTraceroute retires the PREVIOUS onset's path capture on a relapse.
//
// UNCONDITIONALLY, unlike the screenshot — and the asymmetry is the point. A
// screenshot arrives WITH the failing result, so "did this relapse bring one?"
// is answerable right here. A trace is started afterwards and may never
// complete (no capability, rate-limited, agent gone, budget blown), so the only
// way to guarantee the incident never shows a path from the previous outage
// next to a relapse it does not describe is to drop it now and let the new one
// land if it can.
func (s *Service) dropStaleTraceroute(
	ctx context.Context, check *models.Check, incident *models.Incident,
) {
	if s.attachmentStore == nil {
		return
	}

	if _, err := s.attachmentStore.DeleteIncidentAttachment(
		ctx, check.OrganizationUID, incident.UID, attachments.KindTraceroute,
	); err != nil {
		slog.WarnContext(ctx, "Failed to drop stale incident traceroute",
			"incidentUid", incident.UID, "error", err)
	}
}

// tracerouteEnabled resolves check → org → on.
//
// A read error resolves to the DEFAULT (on) rather than to off: the parameter
// row is the org's OVERRIDE, and a database blip must not silently look like an
// operator having turned the feature off.
func (s *Service) tracerouteEnabled(ctx context.Context, check *models.Check) bool {
	if check.TracerouteOnFailure != nil {
		return *check.TracerouteOnFailure
	}

	param, err := s.db.GetOrgParameter(ctx, check.OrganizationUID, models.ParamKeyTracerouteEnabled)
	if err != nil || param == nil {
		return true
	}

	enabled, ok := param.Value[models.ParameterValueKey].(bool)
	if !ok {
		return true
	}

	return enabled
}

// persistScreenshot writes the triggering result's browser capture as the
// incident's screenshot attachment, when there is one.
//
// TRANSITIONS ONLY. This is called from createIncident and reopenIncident and
// nowhere else, which is the whole storage argument of the feature: a 30 s
// browser check that flaps all day produces 2,880 captures, and exactly the
// handful that opened or reopened an incident are kept. Every other capture
// only ever existed in the worker's memory and dies with the result.
//
// Best-effort: a storage failure is logged and the incident proceeds.
func (s *Service) persistScreenshot(
	ctx context.Context, check *models.Check, incident *models.Incident,
	result *models.Result, trigger string,
) {
	if result == nil || result.Diagnostics == nil || result.Diagnostics.Screenshot == nil {
		return
	}

	shot := result.Diagnostics.Screenshot

	// The capture is this incident's evidence from here on, whatever happens
	// below: the check-scoped fallback (persistCheckScreenshot) must not store
	// it a second time under the check.
	shot.Attached = true

	if len(shot.Image) == 0 {
		// The agent path advertises a capture it holds rather than sending the
		// bytes (see checkerdef.Screenshot). Ask for it: the upload arrives
		// out-of-band through POST /api/v1/agent/attachments.
		s.requestAgentScreenshot(ctx, incident, result, shot)

		return
	}

	if s.attachmentStore == nil {
		return
	}

	if _, err := s.attachmentStore.PutIncidentScreenshot(
		ctx, check.OrganizationUID, incident.UID, shot.Image, screenshotDetails(check, result, trigger),
	); err != nil {
		slog.WarnContext(ctx, "Failed to persist incident screenshot",
			"incidentUid", incident.UID, "error", err)
	}
}

// screenshotDetails is the details bag every stored capture carries.
func screenshotDetails(check *models.Check, result *models.Result, trigger string) models.JSONMap {
	shot := result.Diagnostics.Screenshot

	details := models.JSONMap{
		attachments.DetailKeyTrigger:  trigger,
		attachments.DetailKeyCheckUID: check.UID,
	}

	if !shot.CapturedAt.IsZero() {
		details[attachments.DetailKeyCapturedAt] = shot.CapturedAt.UTC().Format(time.RFC3339)
	}

	// Region comes from the PERSISTED result row, never from the checker: a
	// deported agent must not be the authority on where it ran.
	if result.Region != nil {
		details[attachments.DetailKeyRegion] = *result.Region
	}

	return details
}

// persistCheckScreenshot keeps a capture that no incident took (spec
// 2026-09-25-34), under the check-scoped topic `checks/<uid>/screenshot`.
//
// It runs after the whole result pipeline, on every path out of it, so it
// catches every failing run that neither opened nor reopened an incident — a
// validating run, a blip that recovered inside the confirmation period, a
// regional (non-quorum) failure, a run of an outage whose incident already
// holds its onset capture, a run inside a maintenance window — and the capture
// of an on-demand run ("Capture now"), which is the only way a HEALTHY run
// ever produces one.
//
// THE BOUND IS RETENTION, NOT A TRANSITION. Unlike persistScreenshot this can
// fire on every failing run of a flapping check, which is why the store keeps
// only the check's last five and purges the oldest
// (attachments.MaxCheckScreenshots). On the agent path the NUMBER of asks is
// not bounded — every such run asks — but each upload lands in the same capped
// topic, and the agent's upload budget for check topics is separate from the
// incident one, so this can never starve an onset capture. OnDemand is only
// trusted after the submission path checked it against the job's lease
// (models.CheckJob.HonorOnDemand).
//
// Best-effort like every attachment write: a failure is logged, the result is
// already processed.
func (s *Service) persistCheckScreenshot(ctx context.Context, check *models.Check, result *models.Result) {
	if check == nil || result == nil || result.Diagnostics == nil || result.Diagnostics.Screenshot == nil {
		return
	}

	shot := result.Diagnostics.Screenshot
	if shot.Attached {
		return
	}

	trigger := attachments.TriggerCheckFailure
	if shot.OnDemand {
		trigger = attachments.TriggerCaptureNow
	} else if !resultIsFailure(result) {
		// A capture on a healthy run that nobody asked for cannot be produced
		// by any checker; refuse it rather than store what we cannot explain.
		return
	}

	if len(shot.Image) == 0 {
		s.requestAgentCheckScreenshot(ctx, check, result, shot)

		return
	}

	if s.attachmentStore == nil {
		return
	}

	if _, err := s.attachmentStore.PutCheckScreenshot(
		ctx, check.OrganizationUID, check.UID, shot.Image, screenshotDetails(check, result, trigger),
	); err != nil {
		slog.WarnContext(ctx, "Failed to persist check screenshot",
			"checkUid", check.UID, "error", err)
	}
}

// requestAgentCheckScreenshot is requestAgentScreenshot for the check-scoped
// topic. The topic is built HERE from the check the server is processing,
// never from anything the agent sent.
func (s *Service) requestAgentCheckScreenshot(
	ctx context.Context, check *models.Check, result *models.Result, shot *checkerdef.Screenshot,
) {
	if s.agentUploads == nil || !shot.Available || shot.CaptureID == "" {
		return
	}

	if result.WorkerUID == nil || *result.WorkerUID == "" {
		return
	}

	s.agentUploads.RequestScreenshotUpload(
		ctx, *result.WorkerUID, shot.CaptureID, attachments.CheckScreenshotTopic(check.UID),
	)
}

// resultIsFailure reports whether a result's own status is a failing verdict.
func resultIsFailure(result *models.Result) bool {
	if result.Status == nil {
		return false
	}

	switch models.ResultStatus(*result.Status) {
	case models.ResultStatusDown, models.ResultStatusTimeout, models.ResultStatusError:
		return true
	case models.ResultStatusCreated, models.ResultStatusRunning, models.ResultStatusUp,
		models.ResultStatusDegraded, models.ResultStatusWarning, models.ResultStatusAbandoned:
		return false
	default:
		return false
	}
}

// requestAgentScreenshot asks the agent that produced this result to upload the
// capture it advertised (spec 2026-08-21-05).
//
// FOR THE INCIDENT TOPIC, the ask is bounded by the state machine: this is
// reached only from persistScreenshot, which is called only from
// createIncident and reopenIncident, so an agent that marks every failing
// result still causes at most ONE incident upload request per open and one per
// reopen.
//
// That is NOT the whole story any more (spec 2026-09-25-34): a marker no
// incident took is asked for under the check-scoped topic by
// requestAgentCheckScreenshot, on EVERY failing run and every honored OnDemand
// run. That path has no structural bound on the number of asks. What bounds its
// cost is the check-scoped retention (the last 5 captures per check, the
// oldest purged row and blob) and the per-agent upload budget, which is kept
// per topic entity so check-scoped uploads can never spend an incident's. An
// OnDemand marker is honored only when the job's lease carried a real "Capture
// now" request (models.CheckJob.HonorOnDemand), so an agent cannot turn
// healthy runs into stored captures either.
//
// The topic is built HERE, from the incident row the server just wrote. Nothing
// about it comes from the agent. captureID is echoed verbatim, which is fine:
// it names a slot in the agent's own memory and never becomes a storage key.
func (s *Service) requestAgentScreenshot(
	ctx context.Context, incident *models.Incident, result *models.Result, shot *checkerdef.Screenshot,
) {
	if s.agentUploads == nil || !shot.Available || shot.CaptureID == "" {
		return
	}

	if result.WorkerUID == nil || *result.WorkerUID == "" {
		return
	}

	s.agentUploads.RequestScreenshotUpload(
		ctx, *result.WorkerUID, shot.CaptureID, attachments.IncidentScreenshotTopic(incident.UID),
	)
}

// dropStaleScreenshot removes the previous onset's evidence when a relapse
// brought none of its own.
//
// Same rule as failureResponse on reopen: a screenshot of the ORIGINAL outage
// shown next to an incident whose current onset is a different failure is
// worse than no screenshot — it invites the reader to diagnose the wrong
// thing. persistScreenshot already replaces on write, so this only has to
// handle the "relapse produced no capture" branch.
func (s *Service) dropStaleScreenshot(
	ctx context.Context, check *models.Check, incident *models.Incident, result *models.Result,
) {
	if s.attachmentStore == nil {
		return
	}

	if result != nil && result.Diagnostics != nil &&
		result.Diagnostics.Screenshot != nil && len(result.Diagnostics.Screenshot.Image) > 0 {
		return
	}

	if _, err := s.attachmentStore.DeleteIncidentAttachment(
		ctx, check.OrganizationUID, incident.UID, attachments.KindScreenshot,
	); err != nil {
		slog.WarnContext(ctx, "Failed to drop stale incident screenshot",
			"incidentUid", incident.UID, "error", err)
	}
}

// publishOpened / publishResolved / publishReopened are the nil-safe wrappers
// every incident-lifecycle call site uses.
func (s *Service) publishOpened(ctx context.Context, incident *models.Incident) {
	if s.publications == nil {
		return
	}

	s.publications.OnIncidentOpened(ctx, incident)
}

func (s *Service) publishResolved(ctx context.Context, incident *models.Incident) {
	if s.publications == nil {
		return
	}

	s.publications.OnIncidentResolved(ctx, incident)
}

func (s *Service) publishReopened(ctx context.Context, incident *models.Incident) {
	if s.publications == nil {
		return
	}

	s.publications.OnIncidentReopened(ctx, incident)
}

func (s *Service) publishCheckDeleted(ctx context.Context, incident *models.Incident) {
	if s.publications == nil {
		return
	}

	s.publications.OnIncidentCheckDeleted(ctx, incident)
}

// IsCheckInActiveMaintenance reports whether the check is inside an active
// maintenance window right now.
//
// Exported because the result-ingest paths call it BEFORE the insert, to tag
// `results.maintenance` (spec 2026-08-20-01): rollup buckets cannot be sliced
// after the fact, so the tag has to exist before aggregation runs. Both this
// call and the one ProcessCheckResult makes go through the same cached
// resolver, so a result tagged as maintenance and an incident suppressed as
// maintenance always agree.
func (s *Service) IsCheckInActiveMaintenance(ctx context.Context, checkUID string) (bool, error) {
	return s.maintenance.IsActive(ctx, checkUID)
}

// MaintenanceResolver exposes the shared resolver so a caller that already
// holds this service does not have to build (and separately cache) its own.
func (s *Service) MaintenanceResolver() *maintenance.Resolver {
	return s.maintenance
}

// SetMaintenanceResolver replaces the service's own resolver with a shared
// one (issue #1615). The app wiring builds ONE resolver per process and hands
// it to every incidents.Service, so a maintenance-window write invalidates a
// single cache and every ingest path (worker, agent, heartbeat, email check)
// re-resolves windows on its next result instead of up to CacheTTL later.
// A nil argument keeps the constructor-built resolver.
func (s *Service) SetMaintenanceResolver(resolver *maintenance.Resolver) {
	if resolver != nil {
		s.maintenance = resolver
	}
}

// ProcessCheckResult processes a check result and manages incidents.
// This is the main entry point called after each check execution.
//
// After the pipeline, whatever path it took, a capture that no incident took
// is kept under the check (spec 2026-09-25-34, see persistCheckScreenshot).
func (s *Service) ProcessCheckResult(ctx context.Context, check *models.Check, result *models.Result) error {
	err := s.processCheckResult(ctx, check, result)

	s.persistCheckScreenshot(ctx, check, result)

	s.queueAIRepair(ctx, check, result)

	return err
}

// processCheckResult is ProcessCheckResult's incident pipeline.
func (s *Service) processCheckResult(ctx context.Context, check *models.Check, result *models.Result) error {
	// Live hint: a result has been persisted for this org (this runs after
	// every save path — executor, remote worker, heartbeat, email check).
	// Coalesced: the publisher bounds bus traffic to ~1 hint/org/sec.
	s.rt.Publish(ctx, check.OrganizationUID, check.UID, realtime.KindResults)

	if result.Status == nil {
		return nil // Skip results without status
	}

	resultStatus := models.ResultStatus(*result.Status)

	wasStale, done, err := s.freshnessAndMaintenance(ctx, check, result, resultStatus)

	// The region's own reading (spec 2026-09-25-10) is recorded after the
	// prelude, whose live-row read supplies the check's CURRENT regions, and
	// before the maintenance return: it is an observation, not an incident
	// decision.
	s.recordRegionState(ctx, check, result, resultStatus)

	if done {
		return err
	}

	// Determine if this is a success, failure, or warning — from the result
	// itself (legacy mode, which every check with one region or a quorum of
	// all its regions stays in), or from the quorum over the check's current
	// regions (spec 2026-09-25-10). See resultSignal.
	//
	// Warning is "up, but something to report": display-only and incident-
	// neutral (modeled on CheckStatusValidating). It updates the visible
	// status and the up<->warning streak edges, but never arms the incident
	// clocks and never opens/resolves an incident. The REGIONAL warning is
	// not that: it is a success for the clocks and the incident, only shown
	// as warning (sig.regional).
	sig, sigErr := s.deriveSignal(ctx, check, result, resultStatus)
	if sigErr != nil {
		return sigErr
	}

	if !sig.known() {
		return nil // Skip initial or unknown statuses
	}

	// Look up any active incident first — we need it to decide between
	// `down` (incident open or threshold crossed) and `validating` (failures
	// observed, threshold not crossed yet, no incident open).
	activeIncident, lookupErr := s.db.FindActiveIncidentByCheckUID(ctx, check.UID)
	if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
		return fmt.Errorf("failed to find active incident: %w", lookupErr)
	}

	sig, now := sig.withIncident(activeIncident), s.clock.Now()
	isSuccess, isFailure, isWarning := sig.isSuccess, sig.isFailure, sig.isWarning

	// The confirmation hold (spec 2026-08-31-06). Computed ONCE, here, because
	// it needs the dependency graph and the ancestors' live rows — pickStatus
	// downstream is a pure function and must not grow a DB dependency. The
	// same decision drives the visible status and the incident open, so the
	// check can never render `down` with no incident behind it.
	holdConfirmation := s.holdForValidatingAncestor(ctx, check, isFailure && sig.openable, activeIncident, now)

	newStatus, newStreak, statusChangedAt := deriveCheckStatus(check, sig, activeIncident, holdConfirmation, now)
	statusChanged := check.Status != newStatus

	// Warning is clock-neutral: it never arms or clears the confirmation /
	// recovery clocks, so a pre-incident failure streak or an open incident's
	// recovery window survives a warning untouched.
	clocks := models.IncidentClockUpdate{}
	if !isWarning {
		clocks = deriveIncidentClocks(check, isSuccess, isFailure, activeIncident, now)
	}

	// Update check status and incident clocks in one atomic UPDATE. Writing
	// both together means a mid-write crash can no longer leave status updated
	// but clocks stale.
	if err := s.db.UpdateCheckStatusAndClocks(
		ctx, check.UID, newStatus, newStreak, statusChangedAt, clocks,
	); err != nil {
		return fmt.Errorf("failed to update check status and clocks: %w", err)
	}

	s.publishStatusHint(ctx, check.OrganizationUID, check.UID, statusChanged)

	// The status-change line is written here, after the write landed, from the
	// in-memory row: the one INFO line a healthy check run can produce.
	logStatusChange(ctx, check, check.Status, newStatus, result, sig.failingRegions())

	if wasStale {
		s.recordMonitoringResumed(ctx, check, activeIncident, now)
	}

	// Update local check object for incident logic
	check.Status = newStatus
	check.StatusStreak = newStreak
	if statusChangedAt != nil {
		check.StatusChangedAt = statusChangedAt
	}
	applyClocks(check, clocks, now)

	// A pending sample's first success (a regional issue and a warning count
	// as one) makes it an ordinary check (spec 2026-12-16-21).
	if isSuccess || isWarning {
		s.markSampleOK(ctx, check)
	}

	// Warning never enters the incident state machine: the visible status and
	// streak have been written above; there is nothing to open or resolve.
	if isWarning {
		return nil
	}

	return s.routeCheckResultWithIncident(ctx, check, result, sig, activeIncident, holdConfirmation)
}

// freshnessAndMaintenance is ProcessCheckResult's prelude: freshness first,
// then the maintenance gate. `done` means the result has been fully handled
// (in maintenance) and ProcessCheckResult must return `err`.
//
// Freshness runs for every REAL result and before anything else — including
// the maintenance early return (spec 2026-09-25-02). The touch advances
// checks.last_result_at, and the row it reads back replaces the in-memory
// status/streak/clocks: `check` may be a claim-time snapshot
// (checkworker/backend.DirectBackend.processIncidents), and the freshness sweep
// may have moved the row to stale and cleared both clocks since.
func (s *Service) freshnessAndMaintenance(
	ctx context.Context, check *models.Check, result *models.Result, resultStatus models.ResultStatus,
) (bool, bool, error) {
	wasStale := false
	if resultStatus.IsRealForFreshness() {
		s.refreshLiveState(ctx, check, result)
		wasStale = check.Status == models.CheckStatusStale
	}

	// A sample the server paused (spec 2026-12-16-21) ignores the results
	// still in flight, from another region for instance: it is disabled.
	if check.SampleState != nil && *check.SampleState == models.SampleStateUnavailable {
		return wasStale, true, nil
	}

	// Skip incident processing if the check is in an active maintenance window
	inMaintenance, mwErr := s.IsCheckInActiveMaintenance(ctx, check.UID)
	if mwErr != nil {
		slog.WarnContext(ctx, "Failed to check maintenance window status",
			"checkUID", check.UID, "error", mwErr)
	}

	if !inMaintenance {
		return wasStale, false, nil
	}

	// Leaving stale, and a new check's first status, are the status writes
	// maintenance does not suppress: otherwise a check that went quiet and
	// came back inside a window would keep reading "No data", and a check
	// added during a window would keep reading "Waiting", until the window
	// ends (#1169).
	firstStatus := check.Status == models.CheckStatusCreated && resultStatus.IsRealForFreshness()
	if wasStale || firstStatus {
		return wasStale, true, s.establishStatusInMaintenance(ctx, check, result, resultStatus, wasStale)
	}

	// DEBUG: this fires on every result for the length of the window, which an
	// operator scheduled on purpose.
	slog.DebugContext(ctx, "Skipping incident processing: check is in maintenance window",
		"checkUID", check.UID)

	return wasStale, true, nil
}

// refreshLiveState advances the check's last_result_at to this result and
// replaces the in-memory status, streak and clocks with the live row's. A
// failure here is logged and the snapshot is used as before: freshness is
// important, but never worth dropping a result's incident processing over.
func (s *Service) refreshLiveState(ctx context.Context, check *models.Check, result *models.Result) {
	now := s.clock.Now()

	resultAt := result.PeriodStart
	if resultAt.IsZero() || resultAt.After(now) {
		resultAt = now
	}

	state, err := s.db.TouchCheckLastResult(ctx, check.UID, resultAt)
	if err != nil {
		slog.WarnContext(ctx, "Failed to record the check's last result time",
			"checkUID", check.UID, "error", err)

		return
	}

	if check.LastResultAt == nil || check.LastResultAt.Before(resultAt) {
		check.LastResultAt = &resultAt
	}

	if state != nil {
		state.Apply(check)
	}
}

// establishStatusInMaintenance writes a stale or newly created check's first
// real result inside a maintenance window. Maintenance still suppresses
// everything incident-shaped:
// no clocks are armed or cleared (the sweep already cleared them), nothing
// opens or resolves. Only the visible status moves, to what the result says —
// with a failure reading `down` only behind an already-open incident and
// `validating` otherwise, so the check never renders down with nothing behind
// it.
func (s *Service) establishStatusInMaintenance(
	ctx context.Context, check *models.Check, result *models.Result, resultStatus models.ResultStatus,
	wasStale bool,
) error {
	activeIncident, lookupErr := s.db.FindActiveIncidentByCheckUID(ctx, check.UID)
	if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
		return fmt.Errorf("failed to find active incident: %w", lookupErr)
	}

	var newStatus models.CheckStatus

	switch {
	case resultStatus == models.ResultStatusUp:
		newStatus = models.CheckStatusUp
	case resultStatus == models.ResultStatusWarning:
		newStatus = models.CheckStatusWarning
	case activeIncident != nil:
		newStatus = models.CheckStatusDown
	default:
		newStatus = models.CheckStatusValidating
	}

	now := s.clock.Now()

	if err := s.db.UpdateCheckStatusAndClocks(
		ctx, check.UID, newStatus, 1, &now, models.IncidentClockUpdate{},
	); err != nil {
		return fmt.Errorf("failed to establish status during maintenance: %w", err)
	}

	s.publishStatusHint(ctx, check.OrganizationUID, check.UID, true)
	logStatusChange(ctx, check, check.Status, newStatus, result, nil)

	if wasStale {
		s.recordMonitoringResumed(ctx, check, activeIncident, now)
	}

	check.Status = newStatus
	check.StatusStreak = 1
	check.StatusChangedAt = &now

	if newStatus == models.CheckStatusUp || newStatus == models.CheckStatusWarning {
		s.markSampleOK(ctx, check)
	}

	return nil
}

// recordMonitoringResumed puts "data resumed" on an open incident's timeline
// when a stale check produces its first real result again. The payload's
// `interruptedSince` is when the check went stale (its status_changed_at,
// read before this result overwrote it). Best-effort: a missing timeline line
// must not fail the result.
func (s *Service) recordMonitoringResumed(
	ctx context.Context, check *models.Check, incident *models.Incident, now time.Time,
) {
	if incident == nil {
		return
	}

	payload := models.JSONMap{
		keyCheckUID:  check.UID,
		keyCheckSlug: derefSlug(check.Slug),
		"resumedAt":  now.UTC().Format(time.RFC3339),
	}

	if check.StatusChangedAt != nil {
		payload["interruptedSince"] = check.StatusChangedAt.UTC().Format(time.RFC3339)
	}

	if err := s.emitEvent(
		ctx, check.OrganizationUID, models.EventTypeIncidentMonitoringResumed, incident, payload,
	); err != nil {
		slog.WarnContext(ctx, "Failed to record monitoring resumed on the incident timeline",
			"checkUID", check.UID, "incidentUid", incident.UID, "error", err)
	}
}

// RecordMonitoringInterrupted puts "monitoring interrupted since <since>" on
// the timeline of the check's open incident, if it has one. Called by the
// freshness sweep right after it moved the check to stale; the incident
// itself is deliberately left open and untouched (spec 2026-09-25-02 §3).
// Returns whether an event was written.
func (s *Service) RecordMonitoringInterrupted(
	ctx context.Context, check *models.Check, since time.Time,
) (bool, error) {
	incident, err := s.db.FindActiveIncidentByCheckUID(ctx, check.UID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && incident == nil) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("find active incident: %w", err)
	}

	payload := models.JSONMap{
		keyCheckUID:  check.UID,
		keyCheckSlug: derefSlug(check.Slug),
		"since":      since.UTC().Format(time.RFC3339),
	}

	if err := s.emitEvent(
		ctx, check.OrganizationUID, models.EventTypeIncidentMonitoringInterrupted, incident, payload,
	); err != nil {
		return false, fmt.Errorf("emit monitoring interrupted: %w", err)
	}

	return true, nil
}

// holdForValidatingAncestor decides whether this failing result must keep the
// check in `validating` instead of letting its confirmation finish, because a
// hard ancestor is itself mid-confirmation (spec 2026-08-31-06).
//
// The graph walk is deliberately gated to the rare pre-open tick: a failure,
// with no incident already open, on the exact result whose confirmation window
// has just elapsed. Every other result — successes, warnings, failures inside
// the confirmation window, failures under an already-open incident — returns
// before touching the database, so the steady-state per-result cost is
// unchanged.
func (s *Service) holdForValidatingAncestor(
	ctx context.Context, check *models.Check, isFailure bool,
	activeIncident *models.Incident, now time.Time,
) bool {
	if !isFailure || activeIncident != nil {
		return false
	}

	// Still inside its own confirmation window: the check stays validating on
	// its own account, so there is nothing to hold.
	if !confirmationElapsedDerive(check, now) {
		return false
	}

	return s.hardAncestorGatesConfirmation(ctx, check, now)
}

// publishStatusHint emits the immediate `checks` live hint when the visible
// check status flipped — dashboards must show a transition within ~2s, so it
// bypasses the coalescing window. No-op when the status is unchanged.
func (s *Service) publishStatusHint(ctx context.Context, orgUID, checkUID string, statusChanged bool) {
	if !statusChanged {
		return
	}
	s.rt.PublishImmediate(ctx, orgUID, checkUID, realtime.KindChecks)
}

// deriveIncidentClocks computes the FirstFailureAt and
// FirstSuccessSinceFailureAt transitions for this result. The flap-reset
// rule is encoded by clearing one when the other is set. The returned
// models.IncidentClockUpdate is tri-state per field: a non-nil pointer sets
// the column, a true Clear* flag sets it to NULL, and the zero value leaves
// the column untouched.
func deriveIncidentClocks(
	check *models.Check, isSuccess, isFailure bool, activeIncident *models.Incident, now time.Time,
) models.IncidentClockUpdate {
	out := models.IncidentClockUpdate{}
	switch {
	case isFailure && activeIncident == nil:
		// First failure (or continuing pre-incident streak): arm the
		// confirmation clock the first time we see a failure on an up check.
		if check.FirstFailureAt == nil {
			t := now
			out.FirstFailureAt = &t
		}
		// This failure may open (or reopen) an incident right after this write,
		// so the recovery clock must not carry over from the *previous*
		// incident: a stale value would let the new incident auto-resolve on
		// its very first success, ignoring the recovery period entirely. The
		// clock is symmetric with FirstFailureAt — each is cleared by the
		// opposite signal.
		if check.FirstSuccessSinceFailureAt != nil {
			out.ClearFirstSuccessSinceFailureAt = true
		}
	case isFailure && activeIncident != nil:
		// Failure during the recovery window resets the recovery clock.
		if check.FirstSuccessSinceFailureAt != nil {
			out.ClearFirstSuccessSinceFailureAt = true
		}
	case isSuccess && activeIncident == nil:
		// Success when no incident is open: clear any pre-incident validating
		// clock so the next failure starts fresh.
		if check.FirstFailureAt != nil {
			out.ClearFirstFailureAt = true
		}
	case isSuccess && activeIncident != nil:
		// First success during an active incident arms the recovery clock.
		//
		// Re-arming a *stale* clock (one predating the incident's onset) rather
		// than only arming an unset one is load-bearing, and pairs with the
		// read-side guard in recoveryElapsed. An incident already open when this
		// code ships carries a clock the clear-on-open above never ran for; the
		// read-side guard would reject that clock forever, and a nil-only check
		// here would never replace it — wedging the incident open until a
		// failure happened to land and clear it. Re-arming makes such rows
		// self-heal on their next success, which is why no backfill migration is
		// needed.
		if staleOrUnarmedRecoveryClock(check, activeIncident) {
			t := now
			out.FirstSuccessSinceFailureAt = &t
		}
	}

	return out
}

// staleOrUnarmedRecoveryClock reports whether the check's recovery clock needs
// to be (re-)armed for this incident: either it was never armed, or it carries
// a value older than the incident's current onset and therefore belongs to a
// previous incident.
func staleOrUnarmedRecoveryClock(check *models.Check, incident *models.Incident) bool {
	if check.FirstSuccessSinceFailureAt == nil {
		return true
	}

	return check.FirstSuccessSinceFailureAt.Before(incidentClockFloor(incident))
}

// incidentClockFloor returns the earliest time a recovery clock may legitimately
// carry for this incident — its current onset: LastReopenedAt when the incident
// has been reopened, StartedAt otherwise. A nil incident yields the zero time,
// so every comparison against the floor is vacuously satisfied and the
// no-incident paths keep their previous behavior.
func incidentClockFloor(incident *models.Incident) time.Time {
	if incident == nil {
		return time.Time{}
	}
	if incident.LastReopenedAt != nil && incident.LastReopenedAt.After(incident.StartedAt) {
		return *incident.LastReopenedAt
	}

	return incident.StartedAt
}

// applyClocks mirrors deriveIncidentClocks's tri-state into the in-memory
// Check, so handleFailure/handleSuccess can read the just-written values.
func applyClocks(check *models.Check, clocks models.IncidentClockUpdate, _ time.Time) {
	if clocks.FirstFailureAt != nil {
		t := *clocks.FirstFailureAt
		check.FirstFailureAt = &t
	} else if clocks.ClearFirstFailureAt {
		check.FirstFailureAt = nil
	}
	if clocks.FirstSuccessSinceFailureAt != nil {
		t := *clocks.FirstSuccessSinceFailureAt
		check.FirstSuccessSinceFailureAt = &t
	} else if clocks.ClearFirstSuccessSinceFailureAt {
		check.FirstSuccessSinceFailureAt = nil
	}
}

// deriveCheckStatus computes the next (status, streak, statusChangedAt) for
// a check given the previous state, this result's success/failure flags, the
// active incident (if any), and the current wall-clock time. Pure function
// to keep ProcessCheckResult under the cyclomatic-complexity cap.
//
// The validating <-> down transitions are treated as sub-states of the same
// failure lifecycle: streak keeps growing across the boundary and
// statusChangedAt is not bumped. Only the up<->failing edge bumps it.
func deriveCheckStatus(
	check *models.Check, sig resultSignal, activeIncident *models.Incident,
	holdConfirmation bool, now time.Time,
) (models.CheckStatus, int, *time.Time) {
	prevWasFailure := check.Status == models.CheckStatusDown ||
		check.Status == models.CheckStatusValidating

	newStatus := pickStatus(check, sig, activeIncident, holdConfirmation, now)

	// A split's status does not depend on which region reported, so neither
	// does its streak: it grows as long as the status holds.
	if sig.split {
		if newStatus == check.Status {
			return newStatus, check.StatusStreak + 1, nil
		}

		return newStatus, 1, &now
	}

	newStreak, statusChangedAt := deriveStreakAndChange(check, sig, prevWasFailure, now)

	// validating <-> down do not bump statusChangedAt: both are sub-states
	// of "the check is failing right now". Warning is not a failure sub-state,
	// so any edge into or out of warning bumps statusChangedAt normally.
	newIsFailure := newStatus == models.CheckStatusDown ||
		newStatus == models.CheckStatusValidating
	if statusChangedAt == nil && check.Status != newStatus &&
		(!prevWasFailure || !newIsFailure) {
		statusChangedAt = &now
	}

	return newStatus, newStreak, statusChangedAt
}

// deriveStreakAndChange computes the next streak count and whether
// statusChangedAt should bump for the up<->failing (and up<->warning) edge.
// A continuing same-state run (up->up, warning->warning, or failing->failing)
// grows the streak; any other transition resets it to 1 and bumps the change
// timestamp.
//
// A regional issue (spec 2026-09-25-10) is shown as warning, so its streak
// runs on the warning side; in legacy mode sig.regional is always false and
// the rule is exactly the per-result one.
func deriveStreakAndChange(
	check *models.Check, sig resultSignal, prevWasFailure bool, now time.Time,
) (int, *time.Time) {
	if (sig.isSuccess && !sig.regional && check.Status == models.CheckStatusUp) ||
		((sig.isWarning || sig.regional) && check.Status == models.CheckStatusWarning) ||
		(sig.isFailure && prevWasFailure) {
		return check.StatusStreak + 1, nil
	}
	t := now

	return 1, &t
}

// pickStatus chooses the externally-visible status for this result. The
// confirmation-elapsed branch falls back to `now` for the very first
// failure (FirstFailureAt isn't persisted yet at this point in
// ProcessCheckResult), which makes the "open immediately"
// (ConfirmationPeriodSeconds == 0) path flip straight to down.
//
// `holdConfirmation` is the confirmation hold (spec 2026-08-31-06): a hard
// ancestor is still validating, so this check's open is being deferred. The
// visible status has to agree with that decision — flipping to `down` here
// while handleFailure declines to open an incident would render a check as
// down with nothing behind it. validating <-> down never bumps
// statusChangedAt, so the hold costs no status churn either.
//
// Two quorum-mode inputs (spec 2026-09-25-10), both inert in legacy mode:
// sig.regional shows a regional issue as warning (fewer than the quorum of
// regions failing), and a quorum failure only flips to `down` on a result
// that itself failed (sig.openable) — the same result that opens the
// incident, so `down` never shows without one. In legacy mode openable ==
// isFailure, so the condition is the per-result one.
func pickStatus(
	check *models.Check, sig resultSignal, activeIncident *models.Incident,
	holdConfirmation bool, now time.Time,
) models.CheckStatus {
	if sig.split {
		return sig.splitStatus(activeIncident)
	}
	if sig.regional {
		return models.CheckStatusWarning
	}
	if sig.isSuccess {
		return models.CheckStatusUp
	}
	// Warning reflects the latest live signal regardless of incident state: it
	// counts as up and never resolves an incident, but the visible status
	// shows what the checker just reported ("up, but something to report").
	if sig.isWarning {
		return models.CheckStatusWarning
	}
	if activeIncident != nil {
		return models.CheckStatusDown
	}
	// A pending sample never confirms (spec 2026-12-16-21): handleFailure
	// opens nothing for it, so it never reads `down` either.
	if sig.isFailure && sig.openable && !holdConfirmation && !check.IsPendingSample() &&
		confirmationElapsedDerive(check, now) {
		return models.CheckStatusDown
	}

	return models.CheckStatusValidating
}

// confirmationElapsedDerive is the in-derive variant of confirmationElapsed:
// a not-yet-persisted FirstFailureAt is read as "the failure starts right
// now", which is what makes ConfirmationPeriodSeconds == 0 flip straight to
// down on the very first failing result.
func confirmationElapsedDerive(check *models.Check, now time.Time) bool {
	firstFailure := now
	if check.FirstFailureAt != nil {
		firstFailure = *check.FirstFailureAt
	}

	confirmation := time.Duration(check.ConfirmationPeriodSeconds) * time.Second

	return !now.Before(firstFailure.Add(confirmation))
}

// routeCheckResultWithIncident dispatches to the incident state machine using
// a pre-fetched active incident (or nil). Extracted from ProcessCheckResult to
// keep cyclomatic complexity manageable; the pre-fetched incident lets the
// validating-state derivation upstream and the state-machine downstream agree
// on what the active incident is for this result.
//
// Incidents are ALWAYS per-check (spec 2026-08-24-14). A check that belongs to
// a check group takes exactly this path too — group membership is an
// organizational and display concept, never an incident-identity one. The
// consolidated "N/M checks down" view is rebuilt at read time (dash0) and at
// the publication layer (status pages) instead of being baked into the row.
//
// In quorum mode a failure signal carried by a result that itself passed
// (sig.openable false: a healthy region reporting while the quorum is
// failing) opens nothing and adds nothing to failure_count — the failing
// regions' own results do that. In legacy mode openable == isFailure.
func (s *Service) routeCheckResultWithIncident(
	ctx context.Context, check *models.Check, result *models.Result, sig resultSignal,
	incident *models.Incident, holdConfirmation bool,
) error {
	if sig.isFailure {
		if !sig.openable {
			return nil
		}

		return s.handleFailure(ctx, check, result, incident, holdConfirmation, sig.eval)
	}

	return s.handleSuccess(ctx, check, result, incident)
}

// handleFailure handles a failed check result.
func (s *Service) handleFailure(
	ctx context.Context, check *models.Check, result *models.Result, incident *models.Incident,
	holdConfirmation bool, eval *regionquorum.Evaluation,
) error {
	// A pending sample opens no incident: it is paused once its grace period
	// is over (spec 2026-12-16-21). Same predicate as pickStatus.
	if incident == nil && check.IsPendingSample() {
		return s.handlePendingSampleFailure(ctx, check, result)
	}

	if incident == nil && !confirmationElapsed(check, s.clock.Now()) {
		// Confirmation window hasn't elapsed; stay validating.
		return nil
	}

	// The confirmation hold (spec 2026-08-31-06): a hard ancestor is itself
	// still validating, so this check's own confirmation does not finish yet —
	// it stays validating for one more tick, exactly like the window branch
	// above. Sitting BEFORE createOrReopenIncident means a reopen-after-
	// cooldown relapse is held by the same rule as a first open.
	if incident == nil && holdConfirmation {
		return nil
	}

	if incident == nil {
		// Threshold met - try to reopen a recently resolved incident before creating a new one
		return s.createOrReopenIncident(ctx, check, result, eval)
	}

	// Update existing incident
	newFailureCount := incident.FailureCount + 1
	update := models.IncidentUpdate{
		FailureCount: &newFailureCount,
	}

	// A health check's failing components can change while the incident stays
	// open: that is an incident update, not silence.
	s.recordComponentChange(ctx, check, result, incident, &update)

	// Check if we should escalate (once per incident)
	if incident.EscalatedAt == nil && newFailureCount >= check.EscalationThreshold {
		now := s.clock.Now()
		update.EscalatedAt = &now

		// More regions may have failed since the incident opened: refresh the
		// snapshot the escalation notification reads. Not refreshed on
		// resolve, which reports the regions that had failed.
		if regions := s.regionsSnapshot(ctx, check, result, eval); regions != nil {
			details := withRegions(incident.Details, regions)
			update.Details = &details
			incident.Details = details
		}
		// Emit escalation event
		if err := s.emitEvent(ctx, check.OrganizationUID, models.EventTypeIncidentEscalated, incident, models.JSONMap{
			keyCheckUID:            check.UID,
			keyCheckSlug:           check.Slug,
			keyCheckName:           check.Name,
			keyFailureCount:        newFailureCount,
			keyEscalationThreshold: check.EscalationThreshold,
		}); err != nil {
			return fmt.Errorf("failed to emit escalation event: %w", err)
		}
	}

	if err := s.db.UpdateIncident(ctx, incident.UID, &update); err != nil {
		return fmt.Errorf("failed to update incident: %w", err)
	}

	return nil
}

// handleSuccess handles a successful check result.
func (s *Service) handleSuccess(
	ctx context.Context, check *models.Check, result *models.Result, incident *models.Incident,
) error {
	if incident == nil {
		// No active incident - nothing to do
		return nil
	}

	if recoveryElapsed(check, incident, s.clock.Now()) {
		return s.resolveIncident(ctx, check, result, incident)
	}

	// Recovery window hasn't elapsed - incident remains active.
	return nil
}

// confirmationElapsed reports whether the configured ConfirmationPeriod
// has passed since the check first started failing. A 0-second period
// means "open immediately on first failure".
func confirmationElapsed(check *models.Check, now time.Time) bool {
	if check.FirstFailureAt == nil {
		return false
	}
	period := time.Duration(check.ConfirmationPeriodSeconds) * time.Second

	return !now.Before(check.FirstFailureAt.Add(period))
}

// recoveryElapsed reports whether the *effective* RecoveryPeriod has passed
// since the first success arrived during the active incident. The effective
// period is flap-aware (see models.Check.EffectiveRecoveryPeriod): a flapping check must
// stay stable progressively longer before auto-resolving. A 0-second base
// period means "resolve immediately on first success".
//
// The clock is scoped to `incident`: a FirstSuccessSinceFailureAt older than
// the incident's onset (see incidentClockFloor) belongs to a previous incident
// and can never resolve this one. That makes the invariant structural rather
// than dependent on every transition remembering to clear the clock.
func recoveryElapsed(check *models.Check, incident *models.Incident, now time.Time) bool {
	if check.FirstSuccessSinceFailureAt == nil {
		return false
	}
	if check.FirstSuccessSinceFailureAt.Before(incidentClockFloor(incident)) {
		return false
	}

	return !now.Before(check.FirstSuccessSinceFailureAt.Add(check.EffectiveRecoveryPeriod()))
}

// bumpFlap updates the check's rolling flap counter for an outage onset at
// `now`. If this is the first-ever outage, or the previous outage is older
// than the flapping window, the counter resets to 0 (this outage starts a
// fresh window). Otherwise it increments — the outage lands inside the active
// window and counts as a flap. LastOutageAt is always advanced to `now`. The
// lazy-reset rule itself lives once on the model
// (models.Check.FlappingWindowElapsed) so this write path and the read-path
// EffectiveFlapCount can never drift apart.
//
// Mutates the in-memory check; the caller persists flap_count / last_outage_at.
func bumpFlap(check *models.Check, now time.Time) {
	if check.FlappingWindowElapsed(now) {
		check.FlapCount = 0
	} else {
		check.FlapCount++
	}

	t := now
	check.LastOutageAt = &t
}

// recordFlap bumps the in-memory flap state for an outage onset and persists
// flap_count / last_outage_at to the check row. Best-effort: a persistence
// failure is logged but never blocks incident creation/reopen — the in-memory
// value still drives this result's effective recovery threshold. Called only
// on the rare incident open/reopen, so the extra write is off the per-result
// hot path (spec 2026-06-30-07).
func (s *Service) recordFlap(ctx context.Context, check *models.Check) {
	bumpFlap(check, s.clock.Now())

	if check.LastOutageAt == nil {
		return
	}

	if err := s.db.UpdateCheckFlapState(ctx, check.UID, check.FlapCount, *check.LastOutageAt); err != nil {
		slog.WarnContext(ctx, "Failed to persist flap state",
			"checkUID", check.UID, "error", err)
	}
}

// createIncident creates a new incident.
func (s *Service) createIncident(
	ctx context.Context, check *models.Check, result *models.Result, eval *regionquorum.Evaluation,
) error {
	// Record this outage onset against the rolling flapping window before the
	// incident is created, so the new incident's effective recovery threshold
	// already reflects the (possibly escalated) flap level.
	s.recordFlap(ctx, check)

	// Generate title
	title, titleI18n := s.generateIncidentTitle(check)

	incident := models.NewIncident(check.OrganizationUID, check.UID, result.PeriodStart, title)
	incident.TitleI18n = titleI18n
	incident.Details = withFailedComponents(check, result, failureDetails(result))
	if regions := s.regionsSnapshot(ctx, check, result, eval); regions != nil {
		incident.Details[regionsDetailsKey] = regions
	}
	// FlapLevel snapshots the flap count recordFlap just bumped, so the
	// incident carries the level it actually opened at (spec 2026-08-24-05).
	incident.FlapLevel = check.FlapCount

	// Roll up under a hard parent if one is open within the correlation window,
	// else under a declared incident covering the check (spec 2026-12-07-01).
	s.applyRollup(ctx, check, incident)
	s.applyCoverage(ctx, check, incident)

	created, err := s.db.CreateIncidentOnLiveCheck(ctx, incident)
	if err != nil {
		return fmt.Errorf("failed to create incident: %w", err)
	}
	if !created {
		return errCheckDeleted
	}

	// After the row exists: the attachment topic is keyed on the incident uid,
	// so there is nothing to attach to before this point.
	s.persistScreenshot(ctx, check, incident, result, attachments.TriggerIncidentOpen)
	s.requestTraceroute(ctx, check, incident, result, attachments.TriggerIncidentOpen)

	// Emit incident created event
	if err := s.emitEvent(ctx, check.OrganizationUID, models.EventTypeIncidentCreated, incident, models.JSONMap{
		keyCheckUID:  check.UID,
		keyCheckSlug: check.Slug,
		keyCheckName: check.Name,
		keyStartedAt: result.PeriodStart,
		keyResultUID: result.UID,
	}); err != nil {
		return fmt.Errorf("failed to emit incident created event: %w", err)
	}

	// Forward rollup: this check may itself be a hard parent whose dependents
	// already opened and are already paging. The parent confirming LAST is the
	// normal ordering (spec 2026-08-24-15), so re-evaluate them now.
	s.rollUpExistingChildren(ctx, check, incident, incident.StartedAt)

	// A real outage supersedes any open degraded incident on the same check: the
	// degraded one resolves as `escalated` and this incident carries the
	// provenance pointer (spec 2026-09-22-03). No kind mutation, no promotion.
	s.resolveDegradedForOutage(ctx, incident)

	s.publishOpened(ctx, incident)

	return nil
}

// resolveIncident resolves an active incident.
func (s *Service) resolveIncident(
	ctx context.Context, check *models.Check, result *models.Result, incident *models.Incident,
) error {
	resolvedState := models.IncidentStateResolved
	resolvedAt := result.PeriodStart
	resolutionType := models.ResolutionTypeAuto

	update := models.IncidentUpdate{
		State:          &resolvedState,
		ResolvedAt:     &resolvedAt,
		ResolutionType: &resolutionType,
	}

	if err := s.db.UpdateIncident(ctx, incident.UID, &update); err != nil {
		return fmt.Errorf("failed to resolve incident: %w", err)
	}

	// Calculate duration
	durationSeconds := int64(resolvedAt.Sub(incident.StartedAt).Seconds())

	// Emit incident resolved event
	if err := s.emitEvent(ctx, check.OrganizationUID, models.EventTypeIncidentResolved, incident, models.JSONMap{
		keyCheckUID:        check.UID,
		keyCheckSlug:       check.Slug,
		keyCheckName:       check.Name,
		keyResolvedAt:      resolvedAt,
		keyDurationSeconds: durationSeconds,
		keyTotalFailures:   incident.FailureCount,
		keyResolutionType:  resolutionType,
	}); err != nil {
		return fmt.Errorf("failed to emit incident resolved event: %w", err)
	}

	// Keep the incident object in step with the row we just wrote, so the
	// publication hook sees a resolved incident rather than a stale active one.
	incident.State = resolvedState
	incident.ResolvedAt = &resolvedAt
	incident.ResolutionType = &resolutionType

	s.publishResolved(ctx, incident)

	// Re-evaluate any rolled-up children: those still down need to page now.
	if err := s.reEvaluateRollupChildren(ctx, incident); err != nil {
		slog.WarnContext(ctx, "Failed to re-evaluate rollup children",
			"parentIncidentUid", incident.UID, "error", err)
	}

	return nil
}

// createOrReopenIncident tries to reopen a recently resolved incident, or creates a new one.
func (s *Service) createOrReopenIncident(
	ctx context.Context, check *models.Check, result *models.Result, eval *regionquorum.Evaluation,
) error {
	err := s.openOrReopenIncident(ctx, check, result, eval)
	if errors.Is(err, errCheckDeleted) {
		slog.InfoContext(ctx, "Skipping incident open: check was deleted", "checkUID", check.UID)

		return nil
	}

	return err
}

// errCheckDeleted reports that the check was soft-deleted under an incident
// open or reopen, which therefore wrote nothing.
var errCheckDeleted = errors.New("check was deleted")

// openOrReopenIncident reopens a recently resolved incident, or creates one.
//
// A result that was in flight when its check was deleted must not open (or
// reopen) an incident on it: nothing would ever close it (spec 2026-10-08-02).
// The write itself carries that guard, serialized with DeleteCheck on the
// check row (spec 2026-12-03-02): a read beforehand raced with the delete and
// leaked an active incident on a deleted check. Either write returns
// errCheckDeleted then.
func (s *Service) openOrReopenIncident(
	ctx context.Context, check *models.Check, result *models.Result, eval *regionquorum.Evaluation,
) error {
	reopened, err := s.tryReopenIncident(ctx, check, result, eval)
	if err != nil {
		return err
	}
	if reopened {
		return nil
	}

	return s.createIncident(ctx, check, result, eval)
}

const defaultCooldownMultiplier = 5

// calculateCooldown returns the cooldown duration for incident reopening based on check period.
func calculateCooldown(check *models.Check) time.Duration {
	multiplier := defaultCooldownMultiplier
	if check.ReopenCooldownMultiplier != nil {
		multiplier = *check.ReopenCooldownMultiplier
	}

	if multiplier == 0 {
		return 0 // Reopening disabled
	}

	period := time.Duration(check.Period)
	cooldown := time.Duration(multiplier) * period

	const minCooldown = 2 * time.Minute
	const maxCooldown = 30 * time.Minute

	if cooldown < minCooldown {
		cooldown = minCooldown
	}
	if cooldown > maxCooldown {
		cooldown = maxCooldown
	}

	return cooldown
}

// effectiveRecoveryPeriodSeconds reports the *adaptive* recovery threshold (in
// seconds) currently in force for this check, so the reopen-event payload's
// `effective_recovery_threshold` carries the true number downstream
// notifications should show. With flapping off (or no flaps accumulated) this
// equals the configured RecoveryPeriodSeconds; with flapping active it reflects
// the per-flap backoff and cap. See spec 2026-06-30-07.
func effectiveRecoveryPeriodSeconds(check *models.Check) int {
	return int(check.EffectiveRecoveryPeriod() / time.Second)
}

// tryReopenIncident looks for a recently resolved incident and reopens it if appropriate.
// Returns true if an incident was reopened.
func (s *Service) tryReopenIncident(
	ctx context.Context, check *models.Check, result *models.Result, eval *regionquorum.Evaluation,
) (bool, error) {
	cooldown := calculateCooldown(check)
	if cooldown == 0 {
		return false, nil // Reopening disabled for this check
	}
	since := s.clock.Now().Add(-cooldown)

	incident, err := s.db.FindRecentlyResolvedIncidentByCheckUID(ctx, check.UID, since)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("failed to find recently resolved incident: %w", err)
	}

	// Guard: don't reopen manually resolved incidents (has acknowledged_by)
	if incident.AcknowledgedBy != nil {
		return false, nil
	}

	// We intentionally do not gate reopening on check.UpdatedAt vs ResolvedAt.
	// UpdatedAt is bumped by every result write (status, streak and the incident
	// clocks all persist through UpdateCheckStatusAndClocks), so it churns on each
	// probe and is always after ResolvedAt — using it here blocked every
	// legitimate fast relapse. Suppressing a reopen after a genuine config change
	// would need a dedicated config-modified timestamp, which does not exist yet;
	// within the short reopen cooldown the reattach is the right behavior.

	return true, s.reopenIncident(ctx, check, result, incident, eval)
}

// reopenDetails is the incident's details after a relapse: the relapse's
// last_failure, and a regions snapshot describing the relapse (dropped when
// the check no longer has several regions).
func (s *Service) reopenDetails(
	ctx context.Context, check *models.Check, result *models.Result, incident *models.Incident,
	eval *regionquorum.Evaluation,
) models.JSONMap {
	details := lastFailureDetails(incident.Details, result)

	if regions := s.regionsSnapshot(ctx, check, result, eval); regions != nil {
		details[regionsDetailsKey] = regions
	} else {
		delete(details, regionsDetailsKey)
	}

	return details
}

// writeReopen persists a reopen, provided the check is still live (spec
// 2026-12-03-02): errCheckDeleted otherwise.
func (s *Service) writeReopen(
	ctx context.Context, check *models.Check, incident *models.Incident, update *models.IncidentUpdate,
) error {
	reopened, err := s.db.ReopenIncidentOnLiveCheck(ctx, check.UID, incident.UID, update)
	if err != nil {
		return fmt.Errorf("failed to reopen incident: %w", err)
	}
	if !reopened {
		return errCheckDeleted
	}

	return nil
}

// reopenIncident reopens a previously resolved incident.
func (s *Service) reopenIncident(
	ctx context.Context, check *models.Check, result *models.Result, incident *models.Incident,
	eval *regionquorum.Evaluation,
) error {
	now := s.clock.Now()

	// A reopen is an outage onset too — and a fast relapse is the strongest
	// flap signal — so it counts against the flapping window. Bump before
	// emitting the reopened event so keyEffectiveRecoveryThreshold reflects the
	// escalated level.
	s.recordFlap(ctx, check)

	activeState := models.IncidentStateActive
	newRelapseCount := incident.RelapseCount + 1
	newFailureCount := incident.FailureCount + 1
	newDetails := s.reopenDetails(ctx, check, result, incident, eval)
	// FlapLevel snapshots the flap count recordFlap just bumped above, so a
	// reopened incident reflects the escalated level it reopened at (spec
	// 2026-08-24-05) — mirrors the same assignment in createIncident.
	newFlapLevel := check.FlapCount

	update := models.IncidentUpdate{
		State:               &activeState,
		ClearResolvedAt:     true,
		RelapseCount:        &newRelapseCount,
		FlapLevel:           &newFlapLevel,
		LastReopenedAt:      &now,
		FailureCount:        &newFailureCount,
		Details:             &newDetails,
		ClearAcknowledgedAt: true,
		ClearAcknowledgedBy: true,
	}

	// Re-evaluate rollup on reopen — a hard parent could have started failing
	// in the cooldown window between resolve and reopen.
	tmp := *incident
	tmp.StartedAt = result.PeriodStart
	tmp.PagingSuppressed = false
	tmp.CausedByIncidentUID = nil
	s.applyRollup(ctx, check, &tmp)
	s.applyCoverage(ctx, check, &tmp)

	suppressed := tmp.PagingSuppressed
	update.PagingSuppressed = &suppressed

	if tmp.CausedByIncidentUID != nil {
		update.CausedByIncidentUID = tmp.CausedByIncidentUID
	} else {
		update.ClearCausedByIncidentUID = true
	}

	incident.PagingSuppressed = suppressed
	incident.CausedByIncidentUID = tmp.CausedByIncidentUID
	incident.Details = newDetails

	if err := s.writeReopen(ctx, check, incident, &update); err != nil {
		return err
	}

	// A reopen is a NEW onset: the relapse's capture replaces the original
	// one, and a relapse with no capture leaves no stale one behind.
	s.dropStaleScreenshot(ctx, check, incident, result)
	s.dropStaleTraceroute(ctx, check, incident)
	s.persistScreenshot(ctx, check, incident, result, attachments.TriggerIncidentReopen)
	s.requestTraceroute(ctx, check, incident, result, attachments.TriggerIncidentReopen)

	// Pass check fields to the incident for notification payload
	incident.RelapseCount = newRelapseCount
	incident.FlapLevel = newFlapLevel

	if err := s.emitEvent(ctx, check.OrganizationUID, models.EventTypeIncidentReopened, incident, models.JSONMap{
		keyCheckUID:                   check.UID,
		keyCheckSlug:                  check.Slug,
		keyCheckName:                  check.Name,
		keyRelapseCount:               newRelapseCount,
		keyResultUID:                  result.UID,
		keyEffectiveRecoveryThreshold: effectiveRecoveryPeriodSeconds(check),
	}); err != nil {
		return fmt.Errorf("failed to emit incident reopened event: %w", err)
	}

	incident.State = activeState
	incident.ResolvedAt = nil

	// A reopen is an onset too: dependents that failed during the relapse may
	// already be open and paging. `result.PeriodStart` — not incident.StartedAt,
	// which still holds the ORIGINAL onset — is the correlation anchor.
	s.rollUpExistingChildren(ctx, check, incident, result.PeriodStart)

	// A relapse is a real outage onset too, so it supersedes any degraded
	// incident that opened while this one was resolved.
	s.resolveDegradedForOutage(ctx, incident)

	s.publishReopened(ctx, incident)

	return nil
}

// generateIncidentTitle returns the stored English title and the recipe the
// dashboard renders it from in the reader's language (incident.title.* keys
// in dash0's locales). It names the check by its name, else its slug: the slug
// of a renamed or cloned check can name something else.
func (s *Service) generateIncidentTitle(check *models.Check) (string, *models.LocalizedText) {
	name := ""
	if check.Name != nil && *check.Name != "" {
		name = *check.Name
	} else if check.Slug != nil && *check.Slug != "" {
		name = *check.Slug
	}

	if name == "" {
		return "Check is down", models.NewLocalizedText(TitleKeyDownUnnamed, nil)
	}

	return name + " is down", models.NewLocalizedText(TitleKeyDown, &models.LocalizedParams{Name: name})
}

// Message keys of generated incident titles. dash0 renders them; the stored
// English title is the fallback for every other reader.
const (
	TitleKeyDown                         = "incident.title.down"
	TitleKeyDownUnnamed                  = "incident.title.downUnnamed"
	TitleKeyDegradedFailures             = "incident.title.degradedFailures"
	TitleKeyDegradedFailuresAvailability = "incident.title.degradedFailuresAvailability"
	TitleKeyDegradedSlow                 = "incident.title.degradedSlow"
	TitleKeySLOFastBurn                  = "incident.title.sloFastBurn"
	TitleKeySLOSlowBurn                  = "incident.title.sloSlowBurn"
)

// emitEvent creates an event for the incident lifecycle. When the payload
// carries a non-empty `actor_uid` (or `actorUid`) string, the recorded event is attributed
// to that user instead of the default system actor — used by the manual
// resolve / ack / snooze paths so the audit trail keeps the operator UID.
func (s *Service) emitEvent(
	ctx context.Context, orgUID string, eventType models.EventType, incident *models.Incident, payload models.JSONMap,
) error {
	actorType := models.ActorTypeSystem
	var actorUID *string
	if payload != nil {
		for _, key := range []string{payloadKeyActorUID, payloadKeyActorUIDCamel} {
			if uid, ok := payload[key].(string); ok && uid != "" {
				actorType = models.ActorTypeUser
				actorUID = &uid

				break
			}
		}
	}

	event := models.NewEvent(orgUID, eventType, actorType)
	event.IncidentUID = &incident.UID
	event.CheckUID = incident.OptionalCheckUID()
	event.ActorUID = actorUID
	event.Payload = payload

	if err := s.db.CreateEvent(ctx, event); err != nil {
		return err
	}

	// Live hint: incident lifecycle and its timeline event are visible state —
	// immediate so an opening incident reaches watching dashboards instantly.
	s.rt.PublishImmediate(ctx, orgUID, incident.CheckUID, realtime.KindIncidents, realtime.KindEvents)

	return s.queueLifecycleNotifications(ctx, orgUID, eventType, incident, payload)
}

// queueLifecycleNotifications decides what, if anything, an emitted incident
// event pages. Split out of emitEvent because the switch has to enumerate
// EVERY event type in the product (exhaustive lint), so it grows with families
// that have nothing to do with incidents — the audit trail added twenty-six of
// them at once.
//
//nolint:funlen // one case per event type (exhaustive lint)
func (s *Service) queueLifecycleNotifications(
	ctx context.Context, orgUID string, eventType models.EventType,
	incident *models.Incident, payload models.JSONMap,
) error {
	switch eventType {
	case models.EventTypeIncidentCreated, models.EventTypeIncidentResolved, models.EventTypeIncidentEscalated,
		models.EventTypeIncidentReopened:
		if incident.PagingSuppressed {
			// Rolled-up child: record the lifecycle event (already done above
			// via CreateEvent) but do not page. Paging is suppressed for the
			// child's entire lifecycle — opened, escalated, and resolved.
			// Timeline observers see closure through the event row / dashboard,
			// not a paging channel. A child that is still down when its parent
			// resolves is un-suppressed first by reEvaluateChild (paging_suppressed
			// flips to false), so it pages normally on its own later resolution.
			return nil
		}

		// People who were PAGED for this incident only ever hear from the
		// escalation machinery, which stops the moment the incident is handled.
		// Without this they are paged and then never told it ended.
		if eventType == models.EventTypeIncidentResolved {
			s.queueResolutionNotice(ctx, orgUID, incident.UID)
		}

		// Every incident — grouped check or not — pages through the per-check
		// fan-out (spec 2026-08-24-14). A correlated infra event that takes
		// several members of one group down now produces one page per member,
		// deliberately: prod and nonprod deserve distinct paging, and the
		// merged group incident silently inherited the escalation state of
		// whichever member happened to fail first.
		if !s.routeLifecycleNotifications(ctx, orgUID, eventType, incident, payload) {
			return nil
		}

		// A degraded incident notifies but never PAGES (spec 2026-09-22-03,
		// resolved open question 2). Its wording is required to read differently
		// from an outage — "people mute both" otherwise — and routing it through
		// the check's escalation policy, which may wake on-call, would undo that
		// on the only surface where it matters. Channel fan-out above already
		// ran, so this is notify-only, not silent.
		if incident.Kind == models.IncidentKindDegraded {
			return nil
		}

		s.scheduleFollowUps(ctx, orgUID, eventType, incident)
	case models.EventTypeCheckCreated, models.EventTypeCheckUpdated,
		models.EventTypeCheckDeleted,
		// An automatic re-placement (spec 2026-09-25-06) is the platform
		// routing around its own outage: recorded on the check's timeline,
		// never paged.
		models.EventTypeCheckPlacementChanged,
		// A captured dns baseline (spec 2026-10-03-04) and a paused first-boot
		// sample that never worked here (spec 2026-12-16-21) are bookkeeping:
		// on the check's timeline, never paged.
		models.EventTypeCheckBaselineCaptured, models.EventTypeCheckSampleUnavailable,
		// A history reset (issue #1211) is an admin action on the check's
		// timeline and in the audit log, never paged.
		// So is a template visibility change (spec 2026-12-17-32).
		models.EventTypeCheckHistoryReset, models.EventTypeCheckTemplateVisibilityChanged,
		// AI repair bookkeeping and token usage (spec 2026-10-03-07): on the
		// check's timeline, never paged. An applied auto-repair notifies its
		// owner by email from the repair itself.
		models.EventTypeCheckAIRepairAttempted, models.EventTypeCheckAIRepairProposed,
		models.EventTypeCheckAIRepairApplied, models.EventTypeCheckAIRepairRevoked, models.EventTypeAIUsage,
		// A health incident's failing components changing (spec
		// 2026-10-03-05) is a timeline update on an incident that already
		// paged: recorded, never paged again.
		models.EventTypeIncidentComponentsChanged,
		// A declared incident's targets changing (spec 2026-12-07-01) is a
		// timeline fact about what it covers: recorded, never paged.
		models.EventTypeIncidentTargetsChanged,
		// Ack and unack DO notify — they simply do not travel through here,
		// exactly like incident.comment. Their transitions call
		// queueAckNotifications / queueUnackNotifications directly, because the
		// fan-out needs the actor attribution this dispatcher never carries and
		// must be ordered after the cancel sweep. Listing them here is what
		// stops this branch being re-read as "acknowledgments are silent".
		models.EventTypeIncidentAcknowledged, models.EventTypeIncidentUnacknowledged,
		models.EventTypeIncidentSnoozed, models.EventTypeIncidentUnsnoozed,
		models.EventTypeIncidentEscalationFailed,
		// A post-mortem edit (spec 2026-11-29-04) is bookkeeping after the
		// fact: on the timeline, never paged.
		models.EventTypeIncidentPostmortemUpdated,
		// A retroactive rollup is recorded on the child's timeline and never
		// paged — the whole point of the attachment is that the child stops
		// paging. See rollup.go.
		models.EventTypeIncidentRolledUp,
		// Detaching a recovered child from its rollup parent un-suppresses it
		// for FUTURE relapses but does not itself page: the child never paged
		// on the way in, so it does not page on the way out. See
		// markRollupDetached in rollup.go.
		models.EventTypeIncidentRollupDetached,
		// Monitoring interrupted / resumed (spec 2026-09-25-02) are timeline
		// facts about OUR ability to measure, not about the target: stale is
		// neither down nor up, so it never pages in either direction.
		models.EventTypeIncidentMonitoringInterrupted, models.EventTypeIncidentMonitoringResumed,
		// A reminder (spec 2026-10-12-16) is sent by the incident_reminder
		// job straight to the check's channels and writes no events row; it
		// never reaches this switch as a lifecycle event.
		models.EventTypeIncidentReminder,
		models.EventTypeStatusUpdateCreated, models.EventTypeStatusUpdateUpdated,
		models.EventTypeStatusUpdateDeleted,
		// Publication lifecycle is the STATUS PAGE's fan-out, not the on-call
		// one: it reaches subscribers and webhooks from the publication
		// service, and an on-call channel must not be paged twice for one
		// outage. See incidentpublications.Service.dispatchWebhooks.
		models.EventTypeStatusPageIncidentPublished,
		models.EventTypeStatusPageIncidentUpdated,
		models.EventTypeStatusPageIncidentResolved,
		// A disabled status-page subscription is likewise the status page's
		// business, and it is already recorded as its own event — paging
		// on-call because a customer's webhook receiver broke would be noise.
		models.EventTypeStatusSubscriberDisabled,
		// A demoted custom domain is likewise the status page's business. It
		// already alerts the organization's admins by email from the sweep
		// (jobtypes.alertCustomDomainDemoted) and there is no anchor check to
		// hang an incident on — incidents.check_uid is NOT NULL — so routing
		// it through the on-call fan-out would mean inventing a fake one.
		models.EventTypeStatusPageCustomDomainDemoted,
		// A region outage (spec 2026-09-25-03) is the PLATFORM failing to
		// watch, not a check's target failing. The region sweep emails the
		// org's owners and admins itself; there is no single anchor check to
		// hang an incident on, and paging on-call for our outage would teach
		// them to ignore theirs.
		models.EventTypeRegionOffline, models.EventTypeRegionRecovered,
		models.EventTypeSigningKeyRotated, models.EventTypeSigningKeyRevoked,
		models.EventTypeAgentConnected, models.EventTypeAgentDisconnected,
		models.EventTypeAgentOutdated, models.EventTypeAgentSealingKeyRotated,
		models.EventTypeAgentOutOfSync, models.EventTypePrivateRegionSealingSwitched,
		models.EventTypeOrgActivationSignupCompleted, models.EventTypeOrgActivationFirstCheckCreated,
		models.EventTypeOrgActivationFirstResultReceived, models.EventTypeOrgActivationFirstNotificationConfigured,
		models.EventTypeOrgActivationFirstIncidentPaged,
		// The security/configuration audit trail (spec 2026-08-21-09) is
		// recorded, never paged. An escalation policy edit is a fact for the
		// audit page; waking the on-call engineer for it would be absurd.
		models.EventTypeAuthLoginSucceeded, models.EventTypeAuthLoginFailed, models.EventTypeAuthLogout,
		models.EventTypeAuthTokenCreated, models.EventTypeAuthTokenRevoked, models.EventTypeKnowledgeReverted,
		models.EventTypeAuthTokenMisuse, models.EventTypeAuthImpersonationStarted,
		models.EventTypeAuthEmailChanged, models.EventTypeAuthUsernameChanged,
		models.EventTypeAuthPasswordReset,
		models.EventTypeAuthSuperAdminChanged, models.EventTypeKnowledgeValidated,
		models.EventTypeMemberInvited, models.EventTypeMemberJoined, models.EventTypeKnowledgeDeleted,
		models.EventTypeMemberRemoved, models.EventTypeMemberRoleChanged,
		models.EventTypeIntegrationCreated, models.EventTypeIntegrationUpdated, models.EventTypeIntegrationDeleted,
		models.EventTypeIntegrationAuditStreamEnabled, models.EventTypeIntegrationAuditStreamUpdated,
		models.EventTypeIntegrationAuditStreamDisabled, models.EventTypeIntegrationAuditStreamSkipped,
		models.EventTypeIntegrationAuditStreamFailing, models.EventTypeIntegrationAuditStreamRecovered,
		models.EventTypeEscalationPolicyCreated, models.EventTypeEscalationPolicyUpdated,
		models.EventTypeEscalationPolicyDeleted, models.EventTypeOrgAuditRetentionChanged,
		models.EventTypeOnCallScheduleCreated, models.EventTypeOnCallScheduleUpdated, models.EventTypeOnCallScheduleDeleted,
		models.EventTypeStatusPageCreated, models.EventTypeStatusPageUpdated,
		models.EventTypeStatusPageDeleted, models.EventTypeMaintenanceWindowCreated, models.EventTypeMaintenanceWindowUpdated,
		models.EventTypeMaintenanceWindowDeleted, models.EventTypeKnowledgeCreated, models.EventTypeKnowledgeUpdated,
		models.EventTypeTeamCreated, models.EventTypeTeamUpdated, models.EventTypeTeamDeleted,
		models.EventTypeTeamMembersChanged, models.EventTypeTeamLinksChanged, models.EventTypeKnowledgeArchived,
		models.EventTypeConfigApplied, models.EventTypeOrgSettingsUpdated, models.EventTypeOrgAuditLogExported,
		models.EventTypeOrgAccessReviewCompleted, models.EventTypeOrgEvidencePackGenerated,
		models.EventTypeOrgTwoFactorRequirementEnabled, models.EventTypeOrgTwoFactorRequirementDisabled,
		models.EventTypeDiscoveryScanStarted, models.EventTypeDiscoveryScanCanceled, models.EventTypeDiscoveryChunkRefused:
		// No notifications for these event types — operator actions, soft
		// escalation failures, status updates, activation milestones, or
		// audit-trail entries.
	case models.EventTypeIncidentComment:
		// Comments DO notify — but never through here. addCommentByOrgUID
		// writes its own event row and calls queueCommentNotifications
		// directly, because the fan-out needs the comment body and the
		// connection it originated from, neither of which emitEvent carries.
		// Listed explicitly so this switch cannot be read as "comments are
		// silent", which is exactly the bug this case used to encode.
	}

	return nil
}

// routeLifecycleNotifications queues the channel fan-out of a lifecycle event:
// the check's channels, or for a declared incident the union of its covered
// checks' channels, else the org's default channels (spec 2026-12-07-01,
// Decision 5). It reports false when there is nowhere to route it (a check
// event without check_uid), which also skips the follow-ups.
func (s *Service) routeLifecycleNotifications(
	ctx context.Context, orgUID string, eventType models.EventType,
	incident *models.Incident, payload models.JSONMap,
) bool {
	checkUID, _ := payload["check_uid"].(string)

	switch {
	case incident.IsDeclared():
		s.queueDeclaredNotifications(ctx, orgUID, incident, eventType)
	case checkUID == "":
		slog.WarnContext(ctx, "Missing check_uid in event payload", "eventType", eventType)

		return false
	default:
		s.queueNotifications(ctx, orgUID, checkUID, incident.UID, eventType)
	}

	return true
}

// queueResolutionNotice enqueues the job that closes the loop with the person
// contacts (Telegram today) paged for this incident.
//
// Same contract as queueNotifications: a failure to enqueue is logged and never
// fails the resolution. An incident that resolved but whose notice job could not
// be created is a missed message; an incident that failed to resolve is an
// outage that never ends.
func (s *Service) queueResolutionNotice(ctx context.Context, orgUID, incidentUID string) {
	config, err := json.Marshal(jobtypes.IncidentResolutionNoticeJobConfig{
		OrganizationUID: orgUID,
		IncidentUID:     incidentUID,
	})
	if err != nil {
		slog.WarnContext(ctx, "Failed to marshal incident resolution notice config",
			"incidentUid", incidentUID, "error", err)

		return
	}

	if _, err := s.jobsSvc.CreateJob(
		ctx, orgUID, string(jobdef.JobTypeIncidentResolutionNotice), config, nil,
	); err != nil {
		slog.WarnContext(ctx, "Failed to create incident resolution notice job",
			"incidentUid", incidentUID, "error", err)
	}
}

// notificationExtras is the per-event-type extra payload a fan-out attaches to
// a notification job.
//
// A struct rather than one parameter per kind: the list only ever grows (a
// comment's body, an acknowledgment's actor, whatever the next event type
// needs), and every existing call site would have to learn a new `nil`
// argument each time. Nil-safe accessors keep the plain lifecycle paths at a
// bare `nil`.
type notificationExtras struct {
	Comment        *notifications.CommentInfo
	Acknowledgment *notifications.AckInfo
}

// comment returns the carried comment, or nil.
func (e *notificationExtras) comment() *notifications.CommentInfo {
	if e == nil {
		return nil
	}

	return e.Comment
}

// acknowledgment returns the carried acknowledgment attribution, or nil.
func (e *notificationExtras) acknowledgment() *notifications.AckInfo {
	if e == nil {
		return nil
	}

	return e.Acknowledgment
}

// enqueueNotificationJob marshals the config, creates a single job row, and
// records the pending audit row. Shared by EVERY fan-out path — per-check,
// group, and comment — so the job config and the audit row can only ever be
// built one way.
//
// extras is nil for plain lifecycle events and carries the per-event-type
// extra payload otherwise (a comment's body/author, an acknowledgment's
// actor); it is the only thing that differs between the paths, which is why
// they are not separate functions.
func (s *Service) enqueueNotificationJob(
	ctx context.Context, orgUID string, conn *models.Integration,
	incidentUID string, eventType models.EventType, extras *notificationExtras,
) {
	config, err := json.Marshal(jobtypes.NotificationJobConfig{
		ConnectionUID:  conn.UID,
		ChannelType:    string(conn.Type),
		IncidentUID:    incidentUID,
		EventType:      string(eventType),
		Comment:        extras.comment(),
		Acknowledgment: extras.acknowledgment(),
	})
	if err != nil {
		slog.WarnContext(ctx, "Failed to marshal notification config",
			"connectionUid", conn.UID,
			"incidentUid", incidentUID,
			"error", err,
		)

		return
	}

	job, err := s.jobsSvc.CreateJob(ctx, orgUID, string(jobdef.JobTypeNotification), config, nil)
	if err != nil {
		slog.WarnContext(ctx, "Failed to create notification job",
			"connectionUid", conn.UID,
			"incidentUid", incidentUID,
			"error", err,
		)

		return
	}

	// Audit: record a pending row so we can later track delivery outcome.
	if auditErr := s.db.CreateIncidentNotification(ctx, models.NewIncidentNotificationForJob(
		orgUID, incidentUID, string(eventType),
		models.IncidentNotificationSourceCheckConnection,
		conn.UID, job.UID, string(conn.Type),
		nil, nil,
	)); auditErr != nil {
		slog.WarnContext(ctx, "failed to create notification audit row", "error", auditErr)
	}
}

// queueNotifications queues notification jobs for an incident event.
func (s *Service) queueNotifications(
	ctx context.Context, orgUID, checkUID, incidentUID string, eventType models.EventType,
) {
	// Get connections for this check
	connections, err := s.db.ListChannelsForCheck(ctx, checkUID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to get connections for check", "checkUid", checkUID, "error", err)
		return // Don't fail incident processing for notification errors
	}

	for _, conn := range connections {
		if !conn.Enabled {
			continue
		}

		s.enqueueNotificationJob(ctx, orgUID, conn, incidentUID, eventType, nil)
	}
}

// scheduleEscalationPolicy resolves the policy that applies to this
// check (check.escalation_policy_uid wins, then check_group's, then
// nil) and schedules cycle 0 of its steps. Best-effort: failures are
// logged but never block incident creation. The cancel sweep keyed on
// `incidentUid` in job config will drop these jobs on ack/snooze/resolve
// with no extra wiring.
func (s *Service) scheduleEscalationPolicy(
	ctx context.Context, orgUID string, incident *models.Incident,
) {
	check, err := jobtypes.LoadIncidentCheck(ctx, s.db, incident, false)
	if err != nil {
		slog.WarnContext(ctx, "escalation: failed to load check", "checkUid", incident.CheckUID, "error", err)

		return
	}

	policyUID := resolveEscalationPolicyUID(ctx, s.db, check)
	if policyUID == "" {
		return
	}

	policy, err := s.db.GetEscalationPolicy(ctx, orgUID, policyUID)
	if err != nil {
		slog.WarnContext(ctx, "escalation: failed to load policy",
			"policyUid", policyUID, "error", err)

		return
	}

	steps, err := s.db.ListEscalationPolicySteps(ctx, policyUID)
	if err != nil {
		slog.WarnContext(ctx, "escalation: failed to load steps",
			"policyUid", policyUID, "error", err)

		return
	}

	if len(steps) == 0 {
		return
	}

	if scheduleErr := jobtypes.ScheduleEscalationCycle(
		ctx, s.jobsSvc, incident, policy, steps, incident.StartedAt, 0, slog.Default(),
	); scheduleErr != nil {
		slog.WarnContext(ctx, "escalation: failed to schedule cycle 0",
			"policyUid", policyUID, "error", scheduleErr)
	}
}

// scheduleFollowUps schedules what follows an incident's first page: the
// escalation policy and the reminders.
func (s *Service) scheduleFollowUps(
	ctx context.Context, orgUID string, eventType models.EventType, incident *models.Incident,
) {
	// Escalation policy fan-out: only on initial open. Resolved /
	// reopened don't start a new paging cycle (resolved is final;
	// reopened is a relapse and the original cycle's pending steps
	// were either fired or canceled).
	if eventType == models.EventTypeIncidentCreated {
		s.scheduleEscalationPolicy(ctx, orgUID, incident)
	}

	// Reminders re-notify the check's channels while the incident stays
	// open and unacknowledged (spec 2026-10-12-16). A reopen starts a new
	// chain: the relapse cleared the acknowledgment.
	if eventType == models.EventTypeIncidentCreated || eventType == models.EventTypeIncidentReopened {
		s.scheduleReminder(ctx, orgUID, incident.UID, s.clock.Now())
	}
}

// scheduleReminder schedules the next reminder of an incident from `from`
// (spec 2026-10-12-16). It re-reads the incident so the paging state it checks
// is the one just written (a reopen clears the acknowledgment in the database,
// not on the caller's copy). Best-effort: a failure is logged and never blocks
// the action that triggered it.
func (s *Service) scheduleReminder(ctx context.Context, orgUID, incidentUID string, from time.Time) {
	incident, err := s.db.GetIncident(ctx, orgUID, incidentUID)
	if err != nil {
		slog.WarnContext(ctx, "reminder: failed to load incident", "incidentUid", incidentUID, "error", err)

		return
	}

	check, err := jobtypes.LoadIncidentCheck(ctx, s.db, incident, false)
	if err != nil {
		slog.WarnContext(ctx, "reminder: failed to load check", "checkUid", incident.CheckUID, "error", err)

		return
	}

	if err := jobtypes.ScheduleIncidentReminder(ctx, s.jobsSvc, s.db, incident, check, from); err != nil {
		slog.WarnContext(ctx, "reminder: failed to schedule", "incidentUid", incidentUID, "error", err)
	}
}

// cancelForSnooze cancels what a snooze silences: notifications due before
// the snooze ends, and every pending reminder whatever its due time (unsnooze
// schedules a fresh one, counted from then). Best-effort, like
// cancelPendingNotifications.
func (s *Service) cancelForSnooze(ctx context.Context, incidentUID string, until time.Time) {
	s.cancelPendingNotifications(ctx, incidentUID, &until)

	if _, err := jobtypes.CancelIncidentReminders(ctx, s.jobsSvc, incidentUID); err != nil {
		slog.WarnContext(ctx, "reminder: failed to cancel", "incidentUid", incidentUID, "error", err)
	}
}

// resolveEscalationPolicyUID picks the effective policy for a check
// (check → group → org default → none). The precedence chain itself lives in
// jobtypes.ResolveEscalationPolicyUID so the Slack on-call mention resolver
// names exactly the humans this scheduling path would page — two copies of the
// chain could drift, and a mention that disagrees with the actual page is
// worse than no mention. This wrapper is kept so the package's white-box tests
// and call sites read unchanged.
func resolveEscalationPolicyUID(ctx context.Context, dbSvc db.Service, check *models.Check) string {
	return jobtypes.ResolveEscalationPolicyUID(ctx, dbSvc, check)
}

// ListIncidentsOptions contains options for listing incidents.
type ListIncidentsOptions struct {
	CheckUIDs      []string
	CheckGroupUID  string
	MemberCheckUID string
	States         []string // "active", "resolved"
	Kinds          []string // models.IncidentKind*; empty means every kind
	Since          *time.Time
	Until          *time.Time
	Cursor         string
	// Ascending lists oldest first; the cursor then means "strictly after".
	Ascending      bool
	Size           int
	WithCheck      bool // Include check details in response
	WithMembers    bool // Include group-incident members and checkGroupSlug in response
	HideSuppressed bool // Hide rolled-up (paging-suppressed) incidents
	CausedByUID    string
}

// CheckResponse represents check details embedded in incident responses.
type CheckResponse struct {
	Slug   *string        `json:"slug,omitempty"`
	Type   string         `json:"type"`
	Config models.JSONMap `json:"config,omitempty"`
}

// IncidentResponse represents an incident in API responses.
type IncidentResponse struct {
	UID string `json:"uid"`
	// Number is the short per-org reference rendered as `#42`. Every human-facing
	// surface (dashboard, Slack, Telegram) addresses the incident by this.
	Number    int64   `json:"number"`
	CheckUID  string  `json:"checkUid,omitempty"`
	CheckSlug *string `json:"checkSlug,omitempty"`
	CheckName *string `json:"checkName,omitempty"`
	// Kind discriminates what the incident is ABOUT: `check` (an outage),
	// `slo_burn` (an error-budget burn alert) or `degraded` (intermittence or
	// latency, spec 2026-09-22-03). Always emitted — the dashboard cannot render
	// an amber band for a degraded episode, or keep it out of an outage count,
	// without being told which it is looking at.
	Kind string `json:"kind"`
	// Source says who opened it: `check` (the check pipeline) or `declared`
	// (a human, spec 2026-11-29-04). A declared incident may have no checkUid.
	Source string `json:"source"`
	// Severity is set on declared incidents only: critical | major | minor.
	Severity string `json:"severity,omitempty"`
	// Postmortem is the markdown post-mortem. Only the detail endpoint
	// carries it; lists carry postmortemUpdatedAt so they can flag one.
	Postmortem          *string    `json:"postmortem,omitempty"`
	PostmortemUpdatedAt *time.Time `json:"postmortemUpdatedAt,omitempty"`
	PostmortemUpdatedBy *string    `json:"postmortemUpdatedBy,omitempty"`
	State               string     `json:"state"`
	StartedAt           time.Time  `json:"startedAt"`
	ResolvedAt          *time.Time `json:"resolvedAt,omitempty"`
	ResolvedBy          *string    `json:"resolvedBy,omitempty"`
	ResolutionType      *string    `json:"resolutionType,omitempty"`
	EscalatedAt         *time.Time `json:"escalatedAt,omitempty"`
	AcknowledgedAt      *time.Time `json:"acknowledgedAt,omitempty"`
	AcknowledgedBy      *string    `json:"acknowledgedBy,omitempty"`
	// AcknowledgedByActor is the RESOLVED identity of the acker — a name to
	// render plus the channel it came from. Populated by the DETAIL endpoint
	// only: resolving it costs a user lookup and an event lookup per incident,
	// which the list endpoint's bounded query budget (spec 2026-08-18-01) does
	// not have, and the surfaces that show an attribution are on the detail
	// page. `acknowledgedBy` alone is NOT a substitute — it is NULL for every
	// Slack, Discord and phone ack.
	AcknowledgedByActor *IncidentActorResponse `json:"acknowledgedByActor,omitempty"`
	SnoozedUntil        *time.Time             `json:"snoozedUntil,omitempty"`
	SnoozedBy           *string                `json:"snoozedBy,omitempty"`
	SnoozeReason        *string                `json:"snoozeReason,omitempty"`
	FailureCount        int                    `json:"failureCount"`
	RelapseCount        int                    `json:"relapseCount"`
	// FlapLevel is the check's flap count at the moment this incident opened
	// or last reopened — 0 (omitted) means it opened at the base level, not
	// escalated by the adaptive-recovery flapping layer. See
	// models.Incident.FlapLevel.
	FlapLevel      int        `json:"flapLevel,omitempty"`
	LastReopenedAt *time.Time `json:"lastReopenedAt,omitempty"`
	Title          *string    `json:"title,omitempty"`
	// TitleI18n is the recipe of a generated title, for rendering it in the
	// reader's language. Absent on titles a person wrote.
	TitleI18n      *models.LocalizedText `json:"titleI18n,omitempty"`
	Description    *string               `json:"description,omitempty"`
	Check          *CheckResponse        `json:"check,omitempty"`
	CheckGroupUID  *string               `json:"checkGroupUid,omitempty"`
	CheckGroupSlug *string               `json:"checkGroupSlug,omitempty"`
	// Targets are the checks and check groups a declared incident covers
	// (spec 2026-12-07-01). Present on every declared incident, absent on
	// the others.
	Targets             []IncidentTargetResponse `json:"targets,omitempty"`
	Members             []IncidentMemberResponse `json:"members,omitempty"`
	CausedByIncidentUID *string                  `json:"causedByIncidentUid,omitempty"`
	PagingSuppressed    bool                     `json:"pagingSuppressed,omitempty"`
	// Details carries the first-failure / latest-relapse snapshot recorded at
	// incident open/reopen (failure_reason, first_result, and — after a
	// relapse — last_failure). See failureDetails / lastFailureDetails.
	Details models.JSONMap `json:"details,omitempty"`
	// Attachments are the incident's stored evidence blobs (today: the browser
	// screenshot of the onset), each with a short-lived signed download URL.
	//
	// Populated by the DETAIL endpoint only. The list endpoint deliberately
	// leaves it empty: signing a URL per attachment per incident on a 100-row
	// page is work nobody asked for, and the list view has nowhere to show one.
	//
	// NEVER PUBLIC — see attachments.Response.
	Attachments []attachments.Response `json:"attachments,omitempty"`
}

// IncidentMemberResponse represents a single member of a group incident.
type IncidentMemberResponse struct {
	CheckUID         string     `json:"checkUid"`
	CheckSlug        *string    `json:"checkSlug,omitempty"`
	CheckName        *string    `json:"checkName,omitempty"`
	JoinedAt         time.Time  `json:"joinedAt"`
	FirstFailureAt   time.Time  `json:"firstFailureAt"`
	LastFailureAt    time.Time  `json:"lastFailureAt"`
	LastRecoveryAt   *time.Time `json:"lastRecoveryAt,omitempty"`
	FailureCount     int        `json:"failureCount"`
	CurrentlyFailing bool       `json:"currentlyFailing"`
}

// ListIncidentsResponse represents the response for listing incidents.
type ListIncidentsResponse struct {
	Data       []IncidentResponse `json:"data"`
	Pagination PaginationResponse `json:"pagination"`
}

// PaginationResponse represents pagination info.
type PaginationResponse struct {
	Total  int64  `json:"total"`
	Cursor string `json:"cursor,omitempty"`
	Size   int    `json:"size"`
}

// incidentSource reads the incident's source, defaulting rows written before
// the column existed (or built in tests) to `check`.
func incidentSource(inc *models.Incident) string {
	if inc.Source == "" {
		return models.IncidentSourceCheck
	}

	return inc.Source
}

// stateToString converts an incident state to a string.
func stateToString(state models.IncidentState) string {
	switch state {
	case models.IncidentStateActive:
		return "active"
	case models.IncidentStateResolved:
		return "resolved"
	default:
		return "unknown"
	}
}

// incidentToResponse converts a model incident to an API response.
func incidentToResponse(inc *models.Incident) IncidentResponse {
	return IncidentResponse{
		UID:                 inc.UID,
		Number:              inc.Number,
		CheckUID:            inc.CheckUID,
		Kind:                inc.Kind,
		Source:              incidentSource(inc),
		Severity:            IncidentSeverity(inc),
		PostmortemUpdatedAt: inc.PostmortemUpdatedAt,
		PostmortemUpdatedBy: inc.PostmortemUpdatedBy,
		State:               stateToString(inc.State),
		StartedAt:           inc.StartedAt,
		ResolvedAt:          inc.ResolvedAt,
		ResolvedBy:          inc.ResolvedBy,
		ResolutionType:      inc.ResolutionType,
		EscalatedAt:         inc.EscalatedAt,
		AcknowledgedAt:      inc.AcknowledgedAt,
		AcknowledgedBy:      inc.AcknowledgedBy,
		SnoozedUntil:        inc.SnoozedUntil,
		SnoozedBy:           inc.SnoozedBy,
		SnoozeReason:        inc.SnoozeReason,
		FailureCount:        inc.FailureCount,
		RelapseCount:        inc.RelapseCount,
		FlapLevel:           inc.FlapLevel,
		LastReopenedAt:      inc.LastReopenedAt,
		Title:               inc.Title,
		TitleI18n:           inc.TitleI18n,
		Description:         inc.Description,
		CheckGroupUID:       inc.CheckGroupUID,
		CausedByIncidentUID: inc.CausedByIncidentUID,
		PagingSuppressed:    inc.PagingSuppressed,
		Details:             inc.Details,
	}
}

// memberToResponse converts a model member row to an API response, optionally
// embedding the resolved check name/slug.
func memberToResponse(member *models.IncidentMemberCheck, check *models.Check) IncidentMemberResponse {
	resp := IncidentMemberResponse{
		CheckUID:         member.CheckUID,
		JoinedAt:         member.JoinedAt,
		FirstFailureAt:   member.FirstFailureAt,
		LastFailureAt:    member.LastFailureAt,
		LastRecoveryAt:   member.LastRecoveryAt,
		FailureCount:     member.FailureCount,
		CurrentlyFailing: member.CurrentlyFailing,
	}

	if check != nil {
		resp.CheckSlug = check.Slug
		resp.CheckName = check.Name
	}

	return resp
}

// loadIncidentMembers populates the Members slice on the response from the
// incident_member_checks rows. Resolves each member's check for slug/name.
func (s *Service) loadIncidentMembers(
	ctx context.Context, orgUID string, inc *models.Incident, resp *IncidentResponse,
) {
	if inc.CheckGroupUID == nil {
		return
	}

	members, err := s.db.ListIncidentMemberChecks(ctx, inc.UID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list incident members for response",
			"incidentUID", inc.UID, "error", err)

		return
	}

	resp.Members = make([]IncidentMemberResponse, 0, len(members))
	for _, member := range members {
		check, _ := s.db.GetCheck(ctx, orgUID, member.CheckUID)
		resp.Members = append(resp.Members, memberToResponse(member, check))
	}

	if group, err := s.db.GetCheckGroup(ctx, orgUID, *inc.CheckGroupUID); err == nil && group != nil {
		resp.CheckGroupSlug = &group.Slug
	}
}

// checkToResponse converts a model check to an embedded check response.
func checkToResponse(check *models.Check) *CheckResponse {
	return &CheckResponse{
		Slug:   check.Slug,
		Type:   check.Type,
		Config: check.Config,
	}
}

// incidentEnrichment holds the batch-loaded data needed to fill in
// IncidentResponse fields for a whole page of incidents: checks (with=check)
// and members/checkGroupSlug (with=members). Built by buildIncidentEnrichment
// with at most 3 DB queries total, regardless of page size.
type incidentEnrichment struct {
	checks            map[string]*models.Check
	membersByIncident map[string][]*models.IncidentMemberCheck
	groups            map[string]*models.CheckGroup
}

// buildIncidentEnrichment collects the check UIDs the page needs (the
// incidents' own checks when withCheck, plus every group incident's member
// check UIDs when withMembers) and issues one batched query per distinct
// need: member rows, check groups, and — merging both the "own check" and
// "member check" cases into a single shared call — checks. A page with no
// group incidents and withMembers=false issues zero member/group queries.
func (s *Service) buildIncidentEnrichment(
	ctx context.Context, orgUID string, incidents []*models.Incident, withCheck, withMembers bool,
) *incidentEnrichment {
	enrichment := &incidentEnrichment{
		checks:            make(map[string]*models.Check),
		membersByIncident: make(map[string][]*models.IncidentMemberCheck),
		groups:            make(map[string]*models.CheckGroup),
	}

	if len(incidents) == 0 {
		return enrichment
	}

	checkUIDSet := make(map[string]struct{})
	if withCheck {
		for _, inc := range incidents {
			checkUIDSet[inc.CheckUID] = struct{}{}
		}
	}

	if withMembers {
		s.loadGroupEnrichment(ctx, orgUID, incidents, enrichment, checkUIDSet)
	}

	if len(checkUIDSet) > 0 {
		checkUIDs := make([]string, 0, len(checkUIDSet))
		for uid := range checkUIDSet {
			checkUIDs = append(checkUIDs, uid)
		}

		checks, err := s.db.GetChecksByUIDs(ctx, orgUID, checkUIDs)
		if err != nil {
			slog.WarnContext(ctx, "Failed to get checks for response", "error", err)
		} else {
			enrichment.checks = checks
		}
	}

	return enrichment
}

// loadGroupEnrichment issues the member-rows and check-groups batch queries
// for a page's group incidents, and folds every member's check UID into
// checkUIDSet so the caller's single checks query resolves them too.
func (s *Service) loadGroupEnrichment(
	ctx context.Context, orgUID string, incidents []*models.Incident,
	enrichment *incidentEnrichment, checkUIDSet map[string]struct{},
) {
	var groupIncidentUIDs []string

	groupUIDSet := make(map[string]struct{})
	for _, inc := range incidents {
		if inc.CheckGroupUID != nil {
			groupIncidentUIDs = append(groupIncidentUIDs, inc.UID)
			groupUIDSet[*inc.CheckGroupUID] = struct{}{}
		}
	}

	if len(groupIncidentUIDs) == 0 {
		return
	}

	membersByIncident, err := s.db.ListIncidentMemberChecksByIncidentUIDs(ctx, groupIncidentUIDs)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list incident members for response", "error", err)
	} else {
		enrichment.membersByIncident = membersByIncident
		for _, members := range membersByIncident {
			for _, member := range members {
				checkUIDSet[member.CheckUID] = struct{}{}
			}
		}
	}

	groupUIDs := make([]string, 0, len(groupUIDSet))
	for uid := range groupUIDSet {
		groupUIDs = append(groupUIDs, uid)
	}

	groups, err := s.db.GetCheckGroupsByUIDs(ctx, orgUID, groupUIDs)
	if err != nil {
		slog.WarnContext(ctx, "Failed to get check groups for response", "error", err)
	} else {
		enrichment.groups = groups
	}
}

// applyIncidentMembers fills in the Members and CheckGroupSlug fields on a
// list-page response row purely from pre-loaded enrichment data — no DB
// calls happen here.
func applyIncidentMembers(enrichment *incidentEnrichment, inc *models.Incident, resp *IncidentResponse) {
	if inc.CheckGroupUID == nil {
		return
	}

	members := enrichment.membersByIncident[inc.UID]
	resp.Members = make([]IncidentMemberResponse, 0, len(members))

	for _, member := range members {
		check := enrichment.checks[member.CheckUID] // nil is fine; memberToResponse tolerates it
		resp.Members = append(resp.Members, memberToResponse(member, check))
	}

	if group, ok := enrichment.groups[*inc.CheckGroupUID]; ok {
		resp.CheckGroupSlug = &group.Slug
	}
}

// stringToState converts a string to an incident state.
func stringToState(s string) (models.IncidentState, bool) {
	switch s {
	case "active":
		return models.IncidentStateActive, true
	case "resolved":
		return models.IncidentStateResolved, true
	default:
		return 0, false
	}
}

// buildListIncidentsFilter builds the DB filter from already-resolved
// options (opts.CheckUIDs has already been resolved to UIDs by ListIncidents
// by this point). Split out so ListIncidents stays under the funlen limit.
func buildListIncidentsFilter(orgUID string, opts *ListIncidentsOptions) *models.ListIncidentsFilter {
	filter := &models.ListIncidentsFilter{
		OrganizationUID: orgUID,
		CheckUIDs:       opts.CheckUIDs,
		CheckGroupUID:   opts.CheckGroupUID,
		MemberCheckUID:  opts.MemberCheckUID,
		Since:           opts.Since,
		Until:           opts.Until,
		HideSuppressed:  opts.HideSuppressed,
		CausedByUID:     opts.CausedByUID,
		Kinds:           opts.Kinds,
		Limit:           opts.Size + 1, // Fetch one extra to determine hasMore
	}

	// Convert state strings to state values. "acked" / "snoozed" are derived
	// states (active + acknowledged_at | snoozed_until) — they imply
	// state=active so the SQL stays consistent (an acked-and-resolved
	// incident shouldn't appear under "acked").
	for _, stateStr := range opts.States {
		switch stateStr {
		case "acked":
			filter.AckedOnly = true
			filter.States = append(filter.States, models.IncidentStateActive)
		case "snoozed":
			filter.SnoozedOnly = true
			filter.States = append(filter.States, models.IncidentStateActive)
		default:
			if state, ok := stringToState(stateStr); ok {
				filter.States = append(filter.States, state)
			}
		}
	}

	return filter
}

// applyListCursor turns the opaque cursor and the order into keyset filter
// fields. In ascending mode it also holds back incidents inside the settle
// window, so a consumer never reads past a row that is not visible yet.
func (s *Service) applyListCursor(filter *models.ListIncidentsFilter, opts *ListIncidentsOptions) {
	if ts, uid, ok := base.DecodeCursor(opts.Cursor); ok {
		filter.CursorTimestamp = &ts
		filter.CursorUID = &uid
	}

	if opts.Ascending {
		settled := s.clock.Now().Add(-base.SettleWindow)
		filter.Ascending = true
		filter.SettledBefore = &settled
	}
}

// nextListCursor is the cursor for the next call. Forward mode always hands one
// out, even on the last page, and an empty page returns the cursor it was
// given so the consumer never loses its position.
func nextListCursor(incidents []*models.Incident, hasMore bool, opts *ListIncidentsOptions) string {
	switch {
	case len(incidents) > 0 && (hasMore || opts.Ascending):
		last := incidents[len(incidents)-1]

		return base.EncodeCursor(last.StartedAt, last.UID)
	case opts.Ascending:
		return opts.Cursor
	default:
		return ""
	}
}

// ListIncidents lists incidents for an organization.
func (s *Service) ListIncidents(
	ctx context.Context, orgSlug string, opts *ListIncidentsOptions,
) (*ListIncidentsResponse, error) {
	// Get organization
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	// Resolve the checkUid filter (uid or slug) before it reaches the DB
	// layer, whose `check_uid IN (?)` filter only applies when the resolved
	// slice is non-empty (models.ListIncidentsFilter.CheckUIDs). If the
	// caller asked for specific checks and NONE of them resolved, that empty
	// slice would otherwise be indistinguishable from "no filter requested"
	// and silently return every incident in the org — so short-circuit to an
	// explicit empty page instead, matching the "unknown identifier -> no
	// match" contract (no DB round trip needed).
	if len(opts.CheckUIDs) > 0 {
		resolvedUIDs, resolveErr := s.resolveCheckIdentifiers(ctx, org.UID, opts.CheckUIDs)
		if resolveErr != nil {
			return nil, resolveErr
		}

		if len(resolvedUIDs) == 0 {
			return &ListIncidentsResponse{
				Data:       []IncidentResponse{},
				Pagination: PaginationResponse{Size: opts.Size, Total: 0},
			}, nil
		}

		opts.CheckUIDs = resolvedUIDs
	}

	filter := buildListIncidentsFilter(org.UID, opts)
	// A check's page also lists the declared incidents covering it, directly
	// or through its group (spec 2026-12-07-01).
	filter.IncludeCoveringDeclared = len(filter.CheckUIDs) > 0

	s.applyListCursor(filter, opts)

	incidents, total, err := s.db.ListIncidents(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("failed to list incidents: %w", err)
	}

	// Determine if there are more results
	hasMore := len(incidents) > opts.Size
	if hasMore {
		incidents = incidents[:opts.Size]
	}

	// Batch-load everything the page needs: checks (with=check) and, when
	// with=members, member rows + their checks + check groups — at most 3
	// queries total regardless of page size (spec 2026-08-18-01).
	enrichment := s.buildIncidentEnrichment(ctx, org.UID, incidents, opts.WithCheck, opts.WithMembers)

	// Build response
	response := &ListIncidentsResponse{
		Data: make([]IncidentResponse, 0, len(incidents)),
		Pagination: PaginationResponse{
			Size:  opts.Size,
			Total: total,
		},
	}

	for _, inc := range incidents {
		incResponse := incidentToResponse(inc)

		// Add check details if requested. Gated on opts.WithCheck (not just
		// map presence) because enrichment.checks may also hold entries
		// fetched purely to resolve member checks under with=members.
		if opts.WithCheck {
			if check, exists := enrichment.checks[inc.CheckUID]; exists {
				incResponse.Check = checkToResponse(check)
				incResponse.CheckSlug = check.Slug
				incResponse.CheckName = check.Name
			}
		}

		// Populate group members for group incidents, when requested.
		if opts.WithMembers {
			applyIncidentMembers(enrichment, inc, &incResponse)
		}

		response.Data = append(response.Data, incResponse)
	}

	responses := make([]*IncidentResponse, len(response.Data))
	for i := range response.Data {
		responses[i] = &response.Data[i]
	}

	s.applyTargets(ctx, org.UID, incidents, responses)

	response.Pagination.Cursor = nextListCursor(incidents, hasMore, opts)

	return response, nil
}

// resolveCheckIdentifiers resolves a mix of check UIDs and slugs to UIDs, the
// same way results.Service.resolveCheckIdentifiers does for `/results`. The
// `check_uid` column is a Postgres uuid, so passing a raw slug straight into
// an `IN (...)` filter fails with "invalid input syntax for type uuid"
// (issue #127) — resolving through GetCheckByUidOrSlug first lets `/incidents`
// accept a slug just like every other check-scoped endpoint. Identifiers that
// don't match any check are silently dropped, matching `/results`: an unknown
// identifier simply yields no match instead of a DB error. The list is
// capped, trimmed and deduped first (checkfilter.Normalize), so each distinct
// identifier costs one lookup, and the loop stops once the context is done.
func (s *Service) resolveCheckIdentifiers(
	ctx context.Context, orgUID string, identifiers []string,
) ([]string, error) {
	ids := checkfilter.Normalize(identifiers)
	uids := make([]string, 0, len(ids))

	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		check, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, id)
		if err == nil && check != nil {
			uids = append(uids, check.UID)
		}
		// Silently ignore identifiers that don't match any check.
	}

	return uids, nil
}

// GetIncidentOptions contains options for getting a single incident.
type GetIncidentOptions struct {
	WithCheck   bool // Include check details in response
	WithMembers bool // Include group-incident members and checkGroupSlug in response
}

// GetIncident gets a single incident by UID.
func (s *Service) GetIncident(
	ctx context.Context, orgSlug, incidentUID string, opts *GetIncidentOptions,
) (*IncidentResponse, error) {
	// Get organization
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	incident, err := s.db.GetIncident(ctx, org.UID, incidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}
		return nil, fmt.Errorf("failed to get incident: %w", err)
	}

	response := incidentToResponse(incident)
	response.Postmortem = incident.Postmortem

	// Always fetch check to populate name and slug
	check, err := s.db.GetCheck(ctx, org.UID, incident.CheckUID)
	if err == nil {
		response.CheckSlug = check.Slug
		response.CheckName = check.Name
		if opts != nil && opts.WithCheck {
			response.Check = checkToResponse(check)
		}
	}

	// Populate group members for group incidents, when requested.
	if opts != nil && opts.WithMembers {
		s.loadIncidentMembers(ctx, org.UID, incident, &response)
	}

	response.AcknowledgedByActor = s.resolveAckActor(ctx, org.UID, incident)

	s.applyTargets(ctx, org.UID, []*models.Incident{incident}, []*IncidentResponse{&response})

	s.loadIncidentAttachments(ctx, org.UID, incident, &response)

	return &response, nil
}

// loadIncidentAttachments fills the response's attachments. Best-effort: a
// storage hiccup must degrade the incident page to "no screenshot", never to a
// 500 on the page an operator opens during an outage.
func (s *Service) loadIncidentAttachments(
	ctx context.Context, orgUID string, incident *models.Incident, resp *IncidentResponse,
) {
	if s.attachmentStore == nil {
		return
	}

	list, err := s.attachmentStore.ListIncidentAttachments(ctx, orgUID, incident.UID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list incident attachments",
			"incidentUid", incident.UID, "error", err)

		return
	}

	resp.Attachments = list
}

// GetIncidentByUID gets an incident by UID, requiring organization UID.
func (s *Service) GetIncidentByUID(ctx context.Context, orgUID, incidentUID string) (*models.Incident, error) {
	incident, err := s.db.GetIncident(ctx, orgUID, incidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}
		return nil, fmt.Errorf("failed to get incident: %w", err)
	}
	return incident, nil
}

// tryEmailAck performs an email-channel ack and returns whether it
// succeeded. Folds the (incident, error) result the magic-link handler
// doesn't need into a single bool so the caller can keep its return type
// simple (nil error after rendering an HTML error page would otherwise trip
// the nilerr lint).
func (s *Service) tryEmailAck(
	ctx context.Context, orgSlug, incidentUID, ackedBy, recipientEmail string,
) bool {
	_, err := s.AcknowledgeIncident(ctx, orgSlug, &AcknowledgeIncidentRequest{
		IncidentUID:         incidentUID,
		AcknowledgedBy:      ackedBy,
		AcknowledgedByEmail: recipientEmail,
		Note:                "",
		Via:                 "email",
	})

	return err == nil
}

// lookupUserUIDByEmail returns the User UID for the given email, or "" if no
// user is found. Used by the magic-link ack path where the recipient may or
// may not be a known platform user.
func (s *Service) lookupUserUIDByEmail(ctx context.Context, email string) string {
	if email == "" {
		return ""
	}

	user, err := s.db.GetUserByEmail(ctx, email)
	if err != nil || user == nil {
		return ""
	}

	return user.UID
}

// AcknowledgeIncidentRequest contains the data needed to acknowledge an incident.
type AcknowledgeIncidentRequest struct {
	IncidentUID    string
	AcknowledgedBy string // User UID or identifier
	// AcknowledgedByEmail is the recipient email for magic-link acks where
	// AcknowledgedBy may be empty (recipient is not a known user). Goes into
	// the event payload so the audit trail is complete.
	AcknowledgedByEmail string
	SlackUserID         string // Slack user ID if acknowledged via Slack
	SlackUsername       string // Slack username for display
	// PhoneNumber is the E.164 number of the caller for phone (DTMF) acks. Goes
	// into the event payload so the audit trail names the acker even when the
	// number belongs to no known platform user.
	PhoneNumber string
	// TelegramActor is the "via Telegram (<first name>)" attribution string.
	// Telegram acks are credited to the SolidPing user the chat is LINKED to,
	// but in a group the person who pressed the button may be somebody else
	// entirely — this records who actually did it, which the user UID alone
	// cannot express.
	TelegramActor string
	// DiscordUserID / DiscordUsername attribute a Discord button ack. Discord
	// users are not SolidPing users, so — exactly like the Slack pair above —
	// these land on the event payload and AcknowledgedBy stays empty.
	DiscordUserID   string
	DiscordUsername string
	// MattermostUserID / MattermostUsername attribute a Mattermost Blocks
	// button ack. Mattermost users have no SolidPing mapping, so the payload
	// is the only record of who pressed the button.
	MattermostUserID   string
	MattermostUsername string
	Note               string // Optional free-text note
	Via                string // "slack", "web", "email", "phone", etc.
	// EchoOriginTeamID names the Slack workspace where this acknowledgment is
	// ALREADY visible, and is therefore the workspace the ack-notice fan-out
	// must skip: the message whose button was pressed is rewritten in place
	// with "Acknowledged by @them", so a second message in the same thread
	// tells the acker something they are already looking at.
	//
	// Set only by the Slack button path. A `/ack` slash command posts nothing
	// visible in the channel, so it must NOT set this — otherwise the one
	// workspace that asked is the one workspace that never hears.
	EchoOriginTeamID string
	// EchoOriginGuildID is the Discord counterpart of EchoOriginTeamID, set
	// only by the Discord button path for the same reason.
	EchoOriginGuildID string
	// EchoOriginMattermostUID names the Mattermost integration whose post was
	// clicked. Its ack notice is skipped because the original post is updated
	// in place with "Acknowledged by @them".
	EchoOriginMattermostUID string
}

// AcknowledgeIncident marks an incident as acknowledged. Accepts the org
// slug (as the HTTP layer always has) and resolves it to a UID internally.
func (s *Service) AcknowledgeIncident(
	ctx context.Context, orgSlug string, req *AcknowledgeIncidentRequest,
) (*models.Incident, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	return s.acknowledgeIncidentByOrgUID(ctx, org.UID, req)
}

// acknowledgeIncidentByOrgUID is the org-UID variant used by internal callers
// (Slack handler, sweeper) that already hold a UID — they skip the slug
// lookup that the public method performs.
func (s *Service) acknowledgeIncidentByOrgUID(
	ctx context.Context, orgUID string, req *AcknowledgeIncidentRequest,
) (*models.Incident, error) {
	// Get the incident
	incident, err := s.db.GetIncident(ctx, orgUID, req.IncidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}
		return nil, fmt.Errorf("failed to get incident: %w", err)
	}

	// Check if already acknowledged
	if incident.AcknowledgedAt != nil {
		slog.InfoContext(ctx, "Incident already acknowledged",
			"incident_uid", incident.UID,
			"acknowledged_at", *incident.AcknowledgedAt,
		)
		return incident, nil // Return existing incident without error
	}

	// Update the incident
	now := s.clock.Now()
	update := models.IncidentUpdate{
		AcknowledgedAt: &now,
	}
	if req.AcknowledgedBy != "" {
		update.AcknowledgedBy = &req.AcknowledgedBy
	}

	if err := s.db.UpdateIncident(ctx, incident.UID, &update); err != nil {
		return nil, fmt.Errorf("failed to update incident: %w", err)
	}

	// Update local copy
	incident.AcknowledgedAt = &now
	incident.AcknowledgedBy = update.AcknowledgedBy

	event := s.buildAcknowledgmentEvent(ctx, orgUID, incident, req)

	if err := s.db.CreateEvent(ctx, event); err != nil {
		slog.WarnContext(ctx, "Failed to create acknowledgment event",
			"incident_uid", incident.UID,
			"error", err,
		)
		// Don't fail the acknowledgment for event creation errors
	}

	s.rt.PublishImmediate(ctx, orgUID, incident.CheckUID, realtime.KindIncidents, realtime.KindEvents)

	s.cancelPendingNotifications(ctx, incident.UID, nil)

	// AFTER the sweep, never before: cancelPendingNotifications soft-deletes
	// every pending job carrying this incident's UID, and an ack notice
	// enqueued first would be swept by the very action that created it.
	//
	// Also strictly past the "already acknowledged" early return above, so a
	// double-click, a retried Slack interaction or a second escalation email
	// being clicked cannot fan out a second round of notices.
	s.queueAckNotifications(ctx, orgUID, incident, req)

	slog.InfoContext(ctx, "Incident acknowledged",
		"incident_uid", incident.UID,
		"via", req.Via,
		"slack_user_id", req.SlackUserID,
	)

	return incident, nil
}

// buildAcknowledgmentEvent assembles the append-only acknowledgment event,
// including the per-transport attribution keys. Split out of
// acknowledgeIncidentByOrgUID because the attribution list only ever grows —
// one branch per chat platform — and the state transition above it should not
// get longer every time a new one ships.
func (s *Service) buildAcknowledgmentEvent(
	ctx context.Context, orgUID string, incident *models.Incident, req *AcknowledgeIncidentRequest,
) *models.Event {
	event := models.NewEvent(orgUID, models.EventTypeIncidentAcknowledged, models.ActorTypeUser)
	event.IncidentUID = &incident.UID
	event.CheckUID = incident.OptionalCheckUID()
	event.Payload = models.JSONMap{
		payloadKeyVia:              req.Via,
		payloadKeyAckSlackUserID:   req.SlackUserID,
		payloadKeyAckSlackUsername: req.SlackUsername,
		payloadKeyAckNote:          req.Note,
		keyCheckUID:                incident.CheckUID,
	}

	// Best-effort: the check may have been deleted since the incident opened;
	// don't fail the acknowledgment over a missing slug/name.
	if check, chkErr := s.db.GetCheck(ctx, orgUID, incident.CheckUID); chkErr == nil && check != nil {
		event.Payload[keyCheckSlug] = check.Slug
		event.Payload[keyCheckName] = check.Name
	}

	// Magic-link acks come in with the recipient email even when the
	// recipient is not a known platform user — record it on the payload so
	// the audit trail names the acker even when actor_uid is NULL.
	if req.AcknowledgedByEmail != "" {
		event.Payload[payloadKeyAckEmail] = req.AcknowledgedByEmail
	}

	// Phone (DTMF) acks record the caller's number, mirroring the email
	// attribution above.
	if req.PhoneNumber != "" {
		event.Payload[payloadKeyAckPhone] = req.PhoneNumber
	}

	// Telegram acks: the credited user is the chat's linked account, so without
	// this the timeline could not tell "the on-call person acked from their DM"
	// apart from "a colleague pressed the button in the team group".
	if req.TelegramActor != "" {
		event.Payload[payloadKeyAckTelegram] = req.TelegramActor
	}

	// Discord acks: same shape as the Slack pair, kept under their own keys so
	// a timeline entry says which chat platform the button lived on.
	if req.DiscordUserID != "" {
		event.Payload[payloadKeyAckDiscordUserID] = req.DiscordUserID
		event.Payload[payloadKeyAckDiscordUser] = req.DiscordUsername
	}

	if req.MattermostUserID != "" {
		event.Payload[payloadKeyMattermostUserID] = req.MattermostUserID
		event.Payload[payloadKeyMattermostUsername] = req.MattermostUsername
	}

	if req.AcknowledgedBy != "" {
		event.ActorUID = &req.AcknowledgedBy
	}

	return event
}

// cancelPendingNotifications soft-deletes future notification jobs for an
// incident. Logs but never returns the error — cancellation is best-effort
// and must not fail the user-visible action that triggered it.
func (s *Service) cancelPendingNotifications(ctx context.Context, incidentUID string, notBefore *time.Time) {
	canceled, err := s.jobsSvc.CancelPendingForIncident(ctx, incidentUID, notBefore)
	if err != nil {
		slog.WarnContext(ctx, "Failed to cancel pending notifications",
			"incident_uid", incidentUID,
			"error", err,
		)

		return
	}

	if canceled > 0 {
		slog.InfoContext(ctx, "Canceled pending notification jobs",
			"incident_uid", incidentUID,
			"count", canceled,
		)
	}
}

// GetCheckByUID gets a check by UID within an organization.
func (s *Service) GetCheckByUID(ctx context.Context, orgUID, checkUID string) (*models.Check, error) {
	return s.db.GetCheck(ctx, orgUID, checkUID)
}

// AcknowledgeIncidentFromSlack marks an incident as acknowledged via Slack.
// This method is used by the Slack integration to acknowledge incidents.
// actor.SlackTeamID is the workspace the ack happened in, and is what the ack-notice
// fan-out skips: the Acknowledge button rewrites its own message in place with
// "acknowledged by @them", so a second message in that workspace tells the
// acker something they are already looking at. Pass "" from any future path
// that posts nothing visible (a `/ack` slash command), or the one workspace
// that asked is the one workspace that never hears.
//
// actor.UserUID is the SolidPing user the Slack account is linked to: the ack
// gets the same write floor as the web route (a joined member at role `user`
// or above), and is credited to that user. The Slack id and name stay on the
// event payload, as the label of who pressed the button.
func (s *Service) AcknowledgeIncidentFromSlack(
	ctx context.Context, orgUID, incidentUID string, actor models.ChatActor,
) (*models.Incident, error) {
	if err := s.requireChatWriter(ctx, orgUID, actor.UserUID); err != nil {
		return nil, err
	}

	return s.acknowledgeIncidentByOrgUID(ctx, orgUID, &AcknowledgeIncidentRequest{
		IncidentUID:      incidentUID,
		AcknowledgedBy:   actor.UserUID,
		SlackUserID:      actor.SlackUserID,
		SlackUsername:    actor.SlackUsername,
		Via:              CommentSourceSlack,
		EchoOriginTeamID: actor.SlackTeamID,
	})
}

// AcknowledgeIncidentFromPhone marks an incident acknowledged via a phone
// (DTMF) callback. The caller's number is recorded on the event payload. Like
// the Slack/email variants it is idempotent and cancels pending escalation jobs.
func (s *Service) AcknowledgeIncidentFromPhone(
	ctx context.Context, orgUID, incidentUID, phone string,
) (*models.Incident, error) {
	return s.acknowledgeIncidentByOrgUID(ctx, orgUID, &AcknowledgeIncidentRequest{
		IncidentUID: incidentUID,
		PhoneNumber: phone,
		Via:         "phone",
	})
}

// AcknowledgeIncidentFromTelegram marks an incident acknowledged from a
// Telegram chat — the inline Acknowledge button or a typed /ack.
//
// userUID is the SolidPing account the chat is linked to (it may be empty when
// the linkage is gone), and actor is the "via Telegram (<first name>)" label of
// whoever actually pressed the button. Like every other channel variant it is
// idempotent and cancels pending escalation jobs.
func (s *Service) AcknowledgeIncidentFromTelegram(
	ctx context.Context, orgUID, incidentUID, userUID, actor string,
) (*models.Incident, error) {
	if err := s.requireChatWriter(ctx, orgUID, userUID); err != nil {
		return nil, err
	}

	return s.acknowledgeIncidentByOrgUID(ctx, orgUID, &AcknowledgeIncidentRequest{
		IncidentUID:    incidentUID,
		AcknowledgedBy: userUID,
		TelegramActor:  actor,
		Via:            "telegram",
	})
}

// requireChatWriter is the write floor of a chat-ops write attributed to a
// SolidPing user: a live account with a live, joined membership in the org, at
// role `user` or above. It mirrors what the web acknowledge/comment routes get
// from the org middleware, so a linked chat can never do more than its owner
// could in the dashboard — and keeps doing nothing once they are removed.
func (s *Service) requireChatWriter(ctx context.Context, orgUID, userUID string) error {
	if userUID == "" {
		return ErrNotOrgMember
	}

	if user, err := s.db.GetUser(ctx, userUID); err != nil || user == nil {
		return ErrNotOrgMember
	}

	member, err := s.db.GetMemberByUserAndOrg(ctx, userUID, orgUID)
	if err != nil || member == nil || member.JoinedAt == nil {
		return ErrNotOrgMember
	}

	if !member.Role.AtLeast(models.MemberRoleUser) {
		return ErrRoleReadOnly
	}

	return nil
}

// AddCommentRequest carries the data needed to append a comment to an
// incident's timeline. Source-specific fields are only read for that source
// (ActorUID for web, the Slack* fields for slack).
type AddCommentRequest struct {
	IncidentUID string
	Text        string
	Source      string // CommentSourceWeb | CommentSourceSlack | CommentSourceTelegram
	// ActorUID is the SolidPing user's UID. Set for the web source and for the
	// telegram source (a verified linked contact always maps to a user).
	ActorUID string
	// Slack attribution (slack source) — the author usually has no SolidPing
	// user, so these go into the payload and ActorUID stays empty.
	SlackUserID   string
	SlackUserName string
	SlackTeamID   string
	SlackTs       string
	// EchoOriginTeamID names the Slack workspace where this comment is ALREADY
	// visible, and is therefore the workspace the fan-out must skip. Set only
	// by the thread-reply ingest path: the author typed the message into the
	// incident's own thread, so re-posting it there repeats their words back
	// at them.
	//
	// Deliberately NOT set for `/comment`: a slash command posts nothing
	// visible, so suppressing the origin workspace would mean the channel that
	// asked for the comment is the one channel that never sees it.
	EchoOriginTeamID string
	// Telegram attribution (telegram source). ActorUID carries the identity;
	// these two are display/provenance detail for the timeline.
	TelegramChatID string
	TelegramActor  string
	// Discord attribution (discord source). Mirrors the Slack quartet.
	DiscordUserID    string
	DiscordUserName  string
	DiscordGuildID   string
	DiscordMessageID string
	// EchoOriginGuildID names the Discord guild where this comment is ALREADY
	// visible — the guild whose incident thread the author typed it into — and
	// is therefore the guild the fan-out must skip. Set only by the thread-reply
	// ingest path, never by the `comment` command, for the same reason as
	// EchoOriginTeamID above.
	EchoOriginGuildID string
	// A2A attribution (a2a source): the AI agent integration that replied.
	IntegrationUID  string
	IntegrationName string
}

// AddComment appends a user-authored comment to an incident's timeline as an
// append-only `incident.comment` event. Accepts the org slug (as the HTTP
// layer always has) and resolves it to a UID internally.
func (s *Service) AddComment(
	ctx context.Context, orgSlug string, req *AddCommentRequest,
) (*models.Event, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	return s.addCommentByOrgUID(ctx, org.UID, req)
}

// AddCommentFromSlack appends a comment ingested from a Slack thread reply.
// Internal callers already hold the org UID (resolved via the reverse thread
// lookup), so this skips the slug lookup AddComment performs. Satisfies the
// slack package's IncidentService interface.
func (s *Service) AddCommentFromSlack(
	ctx context.Context, orgUID, incidentUID, text, slackUserID, slackUserName, slackTeamID, slackTs string,
) (*models.Event, error) {
	return s.addCommentByOrgUID(ctx, orgUID, &AddCommentRequest{
		IncidentUID:      incidentUID,
		Text:             text,
		Source:           CommentSourceSlack,
		SlackUserID:      slackUserID,
		SlackUserName:    slackUserName,
		SlackTeamID:      slackTeamID,
		SlackTs:          slackTs,
		EchoOriginTeamID: slackTeamID,
	})
}

// AddCommentFromSlackCommand appends a comment posted with the `/comment`
// slash command. Same attribution as a thread reply, with one deliberate
// difference: no echo origin. A slash command leaves nothing in the channel,
// so the workspace that typed it must receive the fan-out like everyone else —
// otherwise the one place that asked for the comment is the one place it never
// appears.
func (s *Service) AddCommentFromSlackCommand(
	ctx context.Context, orgUID, incidentUID, text, slackUserID, slackUserName, slackTeamID string,
) (*models.Event, error) {
	return s.addCommentByOrgUID(ctx, orgUID, &AddCommentRequest{
		IncidentUID:   incidentUID,
		Text:          text,
		Source:        CommentSourceSlack,
		SlackUserID:   slackUserID,
		SlackUserName: slackUserName,
		SlackTeamID:   slackTeamID,
	})
}

// AcknowledgeIncidentFromDiscord marks an incident acknowledged from a Discord
// message-component (button) interaction. Same idempotent, escalation-canceling
// path as the Slack variant; only the attribution differs.
//
// actor.UserUID is the SolidPing user the Discord account is linked to: the ack
// gets the same write floor as the web route (a joined member at role `user`
// or above, security finding BE1), and is credited to that user. actor.Author
// carries the Discord id and name, kept on the event payload as the label of
// who pressed the button, and the guild the button was pressed in
// (WorkspaceID, "" in a DM). That guild is skipped by the ack-notice fan-out
// for the same reason as the Slack workspace: that message is rewritten in
// place AND an acknowledgment notice is already posted into the incident's
// thread there.
func (s *Service) AcknowledgeIncidentFromDiscord(
	ctx context.Context, orgUID, incidentUID string, actor models.ChatActor,
) (*models.Incident, error) {
	if err := s.requireChatWriter(ctx, orgUID, actor.UserUID); err != nil {
		return nil, err
	}

	req := &AcknowledgeIncidentRequest{
		IncidentUID:    incidentUID,
		AcknowledgedBy: actor.UserUID,
		Via:            CommentSourceDiscord,
	}

	if author := actor.Author; author != nil {
		req.DiscordUserID = author.UserID
		req.DiscordUsername = author.UserName
		req.EchoOriginGuildID = author.WorkspaceID
	}

	return s.acknowledgeIncidentByOrgUID(ctx, orgUID, req)
}

// AcknowledgeIncidentFromMattermost marks an incident acknowledged from a
// Mattermost Blocks button. Same idempotent, escalation-canceling path as the
// Slack and Discord variants; only the attribution differs. Mattermost users
// have no SolidPing account mapping, so the username lives on the event
// payload and AcknowledgedBy stays empty.
//
// integrationUID is the connection whose post was clicked, skipped by the
// ack-notice fan-out because the action response rewrites that post in place.
func (s *Service) AcknowledgeIncidentFromMattermost(
	ctx context.Context, orgUID, incidentUID, mattermostUserID, mattermostUsername, integrationUID string,
) (*models.Incident, error) {
	return s.acknowledgeIncidentByOrgUID(ctx, orgUID, &AcknowledgeIncidentRequest{
		IncidentUID:             incidentUID,
		MattermostUserID:        mattermostUserID,
		MattermostUsername:      mattermostUsername,
		Via:                     "mattermost",
		EchoOriginMattermostUID: integrationUID,
	})
}

// AddCommentFromDiscord appends a comment ingested from a Discord thread reply.
// The echo origin is set so the guild whose thread the author typed into does
// not get the comment repeated back at them.
func (s *Service) AddCommentFromDiscord(
	ctx context.Context, orgUID, incidentUID, text, discordUserID, discordUserName, guildID, messageID string,
) (*models.Event, error) {
	return s.addCommentByOrgUID(ctx, orgUID, &AddCommentRequest{
		IncidentUID:       incidentUID,
		Text:              text,
		Source:            CommentSourceDiscord,
		DiscordUserID:     discordUserID,
		DiscordUserName:   discordUserName,
		DiscordGuildID:    guildID,
		DiscordMessageID:  messageID,
		EchoOriginGuildID: guildID,
	})
}

// AddCommentFromDiscordCommand appends a comment posted with the bot's
// `comment` command. Separate from AddCommentFromDiscord for the same reason
// the Slack pair is split: a command posts nothing visible in the channel, so
// the originating guild MUST still receive the fan-out.
func (s *Service) AddCommentFromDiscordCommand(
	ctx context.Context, orgUID, incidentUID, text, discordUserID, discordUserName, guildID string,
) (*models.Event, error) {
	return s.addCommentByOrgUID(ctx, orgUID, &AddCommentRequest{
		IncidentUID:     incidentUID,
		Text:            text,
		Source:          CommentSourceDiscord,
		DiscordUserID:   discordUserID,
		DiscordUserName: discordUserName,
		DiscordGuildID:  guildID,
	})
}

// AddCommentFromTelegram appends a comment posted with the Telegram bot's
// /comment command. Unlike Slack, the author is a VERIFIED linked contact, so
// the comment is attributed to their SolidPing user (actorUID) exactly as a
// dashboard comment would be — the Telegram identity is provenance detail, not
// the identity itself. Satisfies the telegramcb package's Commenter interface.
func (s *Service) AddCommentFromTelegram(
	ctx context.Context, orgUID, incidentUID, text, userUID, actor, chatID string,
) (*models.Event, error) {
	if err := s.requireChatWriter(ctx, orgUID, userUID); err != nil {
		return nil, err
	}

	return s.addCommentByOrgUID(ctx, orgUID, &AddCommentRequest{
		IncidentUID:    incidentUID,
		Text:           text,
		Source:         CommentSourceTelegram,
		ActorUID:       userUID,
		TelegramActor:  actor,
		TelegramChatID: chatID,
	})
}

// AddCommentFromA2A records the reply of an AI agent (A2A) integration on the
// incident timeline, authored by the integration. The text is untrusted
// external content: it is stored as is, exactly like a user comment, so the
// dashboard and every channel the comment fans out to escape it the same way.
// Longer text is truncated to MaxCommentLength instead of being refused: an
// agent's report is worth keeping even when it runs long. Satisfies
// services.A2ACommenter.
func (s *Service) AddCommentFromA2A(
	ctx context.Context, orgUID, incidentUID, integrationUID, integrationName, text string,
) (*models.Event, error) {
	return s.addCommentByOrgUID(ctx, orgUID, &AddCommentRequest{
		IncidentUID:     incidentUID,
		Text:            truncateComment(strings.TrimSpace(text)),
		Source:          CommentSourceA2A,
		IntegrationUID:  integrationUID,
		IntegrationName: integrationName,
	})
}

// truncateComment cuts text to MaxCommentLength bytes on a rune boundary,
// ending with an ellipsis when it had to cut.
func truncateComment(text string) string {
	if len(text) <= MaxCommentLength {
		return text
	}

	const ellipsis = "…"

	limit := MaxCommentLength - len(ellipsis)
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}

	return text[:limit] + ellipsis
}

// addCommentByOrgUID is the shared core for both comment sources. It validates
// the body, confirms the incident exists in the org, writes the append-only
// event, and publishes a live `events` hint so watching dashboards refresh.
func (s *Service) addCommentByOrgUID(
	ctx context.Context, orgUID string, req *AddCommentRequest,
) (*models.Event, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, ErrCommentEmpty
	}
	if len(text) > MaxCommentLength {
		return nil, ErrCommentTooLong
	}

	incident, err := s.db.GetIncident(ctx, orgUID, req.IncidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}

		return nil, fmt.Errorf("failed to get incident: %w", err)
	}

	event := models.NewEvent(orgUID, models.EventTypeIncidentComment, models.ActorTypeUser)
	event.IncidentUID = &incident.UID
	event.CheckUID = incident.OptionalCheckUID()

	payload := models.JSONMap{
		payloadKeyCommentText:   text,
		payloadKeyCommentSource: req.Source,
		keyCheckUID:             incident.CheckUID,
	}

	applyCommentAttribution(event, payload, req)

	// Best-effort check identity for rendering, mirroring the ack path — the
	// check may have been deleted since the incident opened.
	if check, chkErr := s.db.GetCheck(ctx, orgUID, incident.CheckUID); chkErr == nil && check != nil {
		payload[keyCheckSlug] = check.Slug
		payload[keyCheckName] = check.Name
	}

	author := s.commentAuthorName(ctx, req)
	if author != "" {
		payload[payloadKeyCommentAuthor] = author
	}

	event.Payload = payload

	if err := s.db.CreateEvent(ctx, event); err != nil {
		return nil, fmt.Errorf("failed to create comment event: %w", err)
	}

	// Live hint: a new timeline event is visible state — immediate so the
	// comment reaches watching dashboards without a manual refresh.
	s.rt.PublishImmediate(ctx, orgUID, incident.CheckUID, realtime.KindEvents)

	// Fan the comment out to the channels handling this incident. Best-effort,
	// exactly like the lifecycle events: a comment that was recorded but not
	// broadcast is a missed message; a comment that failed to record is lost
	// operator knowledge, and the caller has already been told it succeeded.
	s.queueCommentNotifications(ctx, orgUID, incident, req, event, text, author)

	return event, nil
}

// applyCommentAttribution records who authored a comment, in the shape each
// source needs. Split out of addCommentByOrgUID for the same reason as the
// acknowledgment attribution: the list grows once per chat platform, and the
// function that validates and writes the comment should not grow with it.
func applyCommentAttribution(event *models.Event, payload models.JSONMap, req *AddCommentRequest) {
	switch req.Source {
	case CommentSourceWeb:
		if req.ActorUID != "" {
			event.ActorUID = &req.ActorUID
		}
	case CommentSourceSlack:
		// Set by the paths that resolved the Slack author to a SolidPing
		// user (status updates, spec 2026-11-29-04); a thread reply has none.
		if req.ActorUID != "" {
			event.ActorUID = &req.ActorUID
			payload[payloadKeyVia] = CommentSourceSlack
		}

		payload[payloadKeySlackUserID] = req.SlackUserID
		payload[payloadKeySlackUserName] = req.SlackUserName
		payload[payloadKeySlackTeamID] = req.SlackTeamID
		payload[payloadKeySlackTs] = req.SlackTs
	case CommentSourceTelegram:
		if req.ActorUID != "" {
			event.ActorUID = &req.ActorUID
		}

		payload[payloadKeyTelegramChat] = req.TelegramChatID
		payload[payloadKeyVia] = CommentSourceTelegram
	case CommentSourceDiscord:
		payload[payloadKeyDiscordUserID] = req.DiscordUserID
		payload[payloadKeyDiscordUser] = req.DiscordUserName
		payload[payloadKeyDiscordGuild] = req.DiscordGuildID
		payload[payloadKeyDiscordMsgID] = req.DiscordMessageID
	case CommentSourceA2A:
		event.ActorType = models.ActorTypeService
		payload[payloadKeyIntegration] = req.IntegrationUID
	}
}

// commentAuthorName resolves the human label a channel message attributes the
// comment to. Slack carries its own display name, Telegram carries the actor
// label the bot saw, and a dashboard comment is looked up from the user row.
// Returns "" when nothing better than "someone" is known — senders render a
// neutral fallback rather than an empty byline.
func (s *Service) commentAuthorName(ctx context.Context, req *AddCommentRequest) string {
	switch req.Source {
	case CommentSourceSlack:
		return strings.TrimSpace(req.SlackUserName)
	case CommentSourceTelegram:
		if actor := strings.TrimSpace(req.TelegramActor); actor != "" {
			return actor
		}
	case CommentSourceDiscord:
		return strings.TrimSpace(req.DiscordUserName)
	case CommentSourceA2A:
		return a2aAuthorPrefix + strings.TrimSpace(req.IntegrationName)
	}

	if req.ActorUID == "" {
		return ""
	}

	user, err := s.db.GetUser(ctx, req.ActorUID)
	if err != nil || user == nil {
		return ""
	}

	if name := strings.TrimSpace(user.Name); name != "" {
		return name
	}

	return user.Email
}

// queueCommentNotifications fans an incident comment out to the channels
// attached to the incident's check, or — for a group incident — to the union
// of EVERY member check's channels.
//
// Deliberately not filtered to currently-failing members the way a mid-incident
// lifecycle event is: a comment is discussion about the group incident as a
// whole, and a channel that heard it open should hear the discussion even if
// its own member check has since recovered. Same reasoning that puts recovered
// members back in scope for `incident.resolved`.
//
// Two filters apply on top of that set, and both live somewhere reusable
// rather than inline here:
//
//   - notifications.AcceptsEventType — the registry's per-sender opt-out. SMS
//     and voice do not receive comments.
//   - isCommentEchoOrigin — the connection the comment CAME FROM is skipped,
//     or the bot repeats the author's own words back into the thread they just
//     typed them in. (Distinct from the bot_id ingest guard, which stops the
//     re-posted message from being re-ingested; both are needed.)
//
// The v1 scope was check-attached channels ONLY, which left an asymmetry with
// acknowledgments: someone woken by a Telegram page who is on none of the
// check's channels got the page, the ack notice and the resolution notice —
// and never a word of the discussion in between. queueCommentPersonNotice
// closes that (spec 2026-08-28-07).
func (s *Service) queueCommentNotifications(
	ctx context.Context, orgUID string, incident *models.Incident,
	req *AddCommentRequest, event *models.Event, text, author string,
) {
	comment := &notifications.CommentInfo{
		Text:       text,
		AuthorName: author,
		Source:     req.Source,
	}

	// People paged over a person contact (Telegram today) are reached by their
	// own job, exactly as the ack and resolution notices do.
	s.queueCommentPersonNotice(ctx, orgUID, incident, event, text, author)

	for _, conn := range s.commentFanoutConnections(ctx, incident) {
		if !conn.Enabled {
			continue
		}

		if !notifications.AcceptsEventType(conn.Type, string(models.EventTypeIncidentComment)) {
			continue
		}

		if isCommentEchoOrigin(conn, req) {
			slog.DebugContext(ctx, "Skipping comment fan-out to its own origin connection",
				"connectionUid", conn.UID, "incidentUid", incident.UID)

			continue
		}

		s.enqueueNotificationJob(ctx, orgUID, conn, incident.UID, models.EventTypeIncidentComment,
			&notificationExtras{Comment: comment})
	}
}

// commentFanoutConnections resolves the connection set a comment reaches,
// mirroring queueNotifications so a comment lands exactly where the incident's
// own alerts landed. Historical group incidents still fan out over their
// member checks here — the read path for them is deliberately intact.
func (s *Service) commentFanoutConnections(
	ctx context.Context, incident *models.Incident,
) []*models.Integration {
	if incident.IsDeclared() {
		return s.declaredChannels(ctx, incident)
	}

	if incident.CheckGroupUID == nil {
		conns, err := s.db.ListChannelsForCheck(ctx, incident.CheckUID)
		if err != nil {
			slog.WarnContext(ctx, "Failed to load connections for comment fan-out",
				"checkUid", incident.CheckUID, "error", err)

			return nil
		}

		return conns
	}

	members, err := s.db.ListIncidentMemberChecks(ctx, incident.UID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to list group members for comment fan-out",
			"incidentUid", incident.UID, "error", err)

		return nil
	}

	seen := make(map[string]bool)
	out := make([]*models.Integration, 0, len(members))

	for _, member := range members {
		conns, err := s.db.ListChannelsForCheck(ctx, member.CheckUID)
		if err != nil {
			slog.WarnContext(ctx, "Failed to load connections for group member comment fan-out",
				"checkUid", member.CheckUID, "error", err)

			continue
		}

		for _, conn := range conns {
			if seen[conn.UID] {
				continue
			}

			seen[conn.UID] = true

			out = append(out, conn)
		}
	}

	return out
}

// isCommentEchoOrigin reports whether this connection is the one the comment
// was typed in.
//
// Matched at WORKSPACE level for Slack, not per connection row: the incident's
// Slack thread is stored once per incident, so every Slack connection in that
// workspace would post into the very thread the author is reading.
func isCommentEchoOrigin(conn *models.Integration, req *AddCommentRequest) bool {
	switch {
	case req.Source == CommentSourceSlack && conn.Type == models.ConnectionTypeSlack:
		if req.EchoOriginTeamID == "" {
			return false
		}

		settings, err := models.SlackSettingsFromJSONMap(conn.Settings)
		if err != nil || settings == nil {
			return false
		}

		return settings.TeamID == req.EchoOriginTeamID
	case req.Source == CommentSourceDiscord && conn.Type == models.ConnectionTypeDiscord:
		// Guild-level, for the same reason as the Slack workspace match: the
		// incident's Discord thread is stored once per incident, so any
		// connection in that guild would post into the very thread the author
		// is reading.
		if req.EchoOriginGuildID == "" {
			return false
		}

		settings, err := models.DiscordSettingsFromJSONMap(conn.Settings)
		if err != nil || settings == nil {
			return false
		}

		return settings.GuildID == req.EchoOriginGuildID
	default:
		return false
	}
}

// UnacknowledgeIncident clears the acknowledgment on an incident. Use case:
// ack'd by mistake, want escalation to resume. Accepts the org slug.
func (s *Service) UnacknowledgeIncident(
	ctx context.Context, orgSlug, incidentUID, actorUID, via string,
) (*models.Incident, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	return s.unacknowledgeIncidentByOrgUID(ctx, org.UID, incidentUID, actorUID, via)
}

func (s *Service) unacknowledgeIncidentByOrgUID(
	ctx context.Context, orgUID, incidentUID, actorUID, via string,
) (*models.Incident, error) {
	incident, err := s.db.GetIncident(ctx, orgUID, incidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}

		return nil, fmt.Errorf("failed to get incident: %w", err)
	}

	if incident.AcknowledgedAt == nil {
		return incident, nil
	}

	update := models.IncidentUpdate{
		ClearAcknowledgedAt: true,
		ClearAcknowledgedBy: true,
	}
	if err := s.db.UpdateIncident(ctx, incident.UID, &update); err != nil {
		return nil, fmt.Errorf("failed to update incident: %w", err)
	}

	incident.AcknowledgedAt = nil
	incident.AcknowledgedBy = nil

	// Withdrawing an acknowledgment must not leave its notice in flight: a
	// channel hearing "Alice acknowledged this" seconds after the ack was
	// undone is worse than never hearing it, because it stops other people
	// from picking the incident up. Ack already swept everything else pending
	// for this incident, so this sweep can only reach notices the ack itself
	// queued.
	s.cancelPendingNotifications(ctx, incident.UID, nil)

	// BOTH of the following must run AFTER that sweep, never before: it
	// soft-deletes every pending job carrying this incident's UID, so a notice
	// or a resumed escalation step enqueued first would be canceled by the
	// very action that created it.
	//
	// Unack was SILENT under spec 2026-08-24-01. That decision is SUPERSEDED
	// (spec 2026-08-28-07): silence left four people believing an incident was
	// owned when it was not, with the incident's own Slack/Discord alert card
	// still reading "Acknowledged by Alice".
	s.resumeEscalationAfterUnack(ctx, incident)
	s.queueUnackNotifications(ctx, orgUID, incident, actorUID, via)
	// Reminders restart counted from the unack (spec 2026-10-12-16).
	s.scheduleReminder(ctx, orgUID, incident.UID, s.clock.Now())

	event := models.NewEvent(orgUID, models.EventTypeIncidentUnacknowledged, models.ActorTypeUser)
	event.IncidentUID = &incident.UID
	event.CheckUID = incident.OptionalCheckUID()
	event.Payload = models.JSONMap{payloadKeyVia: via, keyCheckUID: incident.CheckUID}
	// Best-effort: the check may have been deleted since the incident opened;
	// don't fail the unacknowledge over a missing slug/name.
	if check, chkErr := s.db.GetCheck(ctx, orgUID, incident.CheckUID); chkErr == nil && check != nil {
		event.Payload[keyCheckSlug] = check.Slug
		event.Payload[keyCheckName] = check.Name
	}

	if actorUID != "" {
		event.ActorUID = &actorUID
	}

	if err := s.db.CreateEvent(ctx, event); err != nil {
		slog.WarnContext(ctx, "Failed to create unack event",
			"incident_uid", incident.UID, "error", err)
	}

	s.rt.PublishImmediate(ctx, orgUID, incident.CheckUID, realtime.KindIncidents, realtime.KindEvents)

	return incident, nil
}

// SnoozeIncidentRequest carries the validated parameters for SnoozeIncident.
// Either Until or Duration must be set; the handler is responsible for
// translating the API form to one of these.
type SnoozeIncidentRequest struct {
	IncidentUID string
	ActorUID    string // user UID, empty for system
	Until       *time.Time
	Duration    *time.Duration
	Reason      string
	Via         string // "web" | "slack" | "email"
}

// SnoozeIncident silences an incident until a future time. Snooze implies
// acknowledgment — silencing an unack'd incident is the worst-of-both-worlds
// state, so the ack is set if missing. Accepts the org slug.
func (s *Service) SnoozeIncident(
	ctx context.Context, orgSlug string, req *SnoozeIncidentRequest,
) (*models.Incident, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	return s.snoozeIncidentByOrgUID(ctx, org.UID, req)
}

func (s *Service) snoozeIncidentByOrgUID(
	ctx context.Context, orgUID string, req *SnoozeIncidentRequest,
) (*models.Incident, error) {
	until, err := s.resolveSnoozeUntil(req)
	if err != nil {
		return nil, err
	}

	incident, err := s.db.GetIncident(ctx, orgUID, req.IncidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}

		return nil, fmt.Errorf("failed to get incident: %w", err)
	}

	now := s.clock.Now()
	update := models.IncidentUpdate{
		SnoozedUntil: &until,
	}
	if req.ActorUID != "" {
		update.SnoozedBy = &req.ActorUID
	}
	if req.Reason != "" {
		update.SnoozeReason = &req.Reason
	}
	if incident.AcknowledgedAt == nil {
		update.AcknowledgedAt = &now
		if req.ActorUID != "" {
			update.AcknowledgedBy = &req.ActorUID
		}
	}

	if err := s.db.UpdateIncident(ctx, incident.UID, &update); err != nil {
		return nil, fmt.Errorf("failed to update incident: %w", err)
	}

	incident.SnoozedUntil = &until
	incident.SnoozedBy = update.SnoozedBy
	incident.SnoozeReason = update.SnoozeReason
	if update.AcknowledgedAt != nil {
		incident.AcknowledgedAt = update.AcknowledgedAt
		incident.AcknowledgedBy = update.AcknowledgedBy
	}

	event := s.buildSnoozeEvent(ctx, orgUID, incident, until, req)

	if err := s.db.CreateEvent(ctx, event); err != nil {
		slog.WarnContext(ctx, "Failed to create snooze event",
			"incident_uid", incident.UID, "error", err)
	}

	s.rt.PublishImmediate(ctx, orgUID, incident.CheckUID, realtime.KindIncidents, realtime.KindEvents)

	s.cancelForSnooze(ctx, incident.UID, until)

	return incident, nil
}

// buildSnoozeEvent assembles the append-only snooze event. Split out so the
// state transition above stays readable and the payload has one home.
func (s *Service) buildSnoozeEvent(
	ctx context.Context, orgUID string, incident *models.Incident,
	until time.Time, req *SnoozeIncidentRequest,
) *models.Event {
	event := models.NewEvent(orgUID, models.EventTypeIncidentSnoozed, models.ActorTypeUser)
	event.IncidentUID = &incident.UID
	event.CheckUID = incident.OptionalCheckUID()
	event.Payload = models.JSONMap{
		"until":       until.Format(time.RFC3339),
		"reason":      req.Reason,
		payloadKeyVia: req.Via,
		keyCheckUID:   incident.CheckUID,
	}
	// Best-effort: the check may have been deleted since the incident opened;
	// don't fail the snooze over a missing slug/name.
	if check, chkErr := s.db.GetCheck(ctx, orgUID, incident.CheckUID); chkErr == nil && check != nil {
		event.Payload[keyCheckSlug] = check.Slug
		event.Payload[keyCheckName] = check.Name
	}

	if req.ActorUID != "" {
		event.ActorUID = &req.ActorUID
	}

	return event
}

// resolveSnoozeUntil normalizes Until / Duration into a single timestamp and
// validates the resulting window. Pulled out so SnoozeIncident stays simple.
func (s *Service) resolveSnoozeUntil(req *SnoozeIncidentRequest) (time.Time, error) {
	now := s.clock.Now()

	var until time.Time

	switch {
	case req.Until != nil:
		until = *req.Until
	case req.Duration != nil:
		until = now.Add(*req.Duration)
	default:
		return time.Time{}, ErrSnoozeMissingDur
	}

	if !until.After(now) {
		return time.Time{}, ErrSnoozeUntilInPast
	}

	if until.Sub(now) > MaxSnoozeDuration {
		return time.Time{}, ErrSnoozeTooLong
	}

	return until, nil
}

// UnsnoozeIncident clears the snooze on an incident. via is "manual" or
// "auto" (the auto sweeper uses "auto"). Accepts the org slug.
func (s *Service) UnsnoozeIncident(
	ctx context.Context, orgSlug, incidentUID, actorUID, via string,
) (*models.Incident, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	return s.unsnoozeIncidentByOrgUID(ctx, org.UID, incidentUID, actorUID, via)
}

func (s *Service) unsnoozeIncidentByOrgUID(
	ctx context.Context, orgUID, incidentUID, actorUID, via string,
) (*models.Incident, error) {
	incident, err := s.db.GetIncident(ctx, orgUID, incidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}

		return nil, fmt.Errorf("failed to get incident: %w", err)
	}

	if incident.SnoozedUntil == nil {
		return incident, nil
	}

	update := models.IncidentUpdate{
		ClearSnoozedUntil: true,
		ClearSnoozedBy:    true,
		ClearSnoozeReason: true,
	}
	if err := s.db.UpdateIncident(ctx, incident.UID, &update); err != nil {
		return nil, fmt.Errorf("failed to update incident: %w", err)
	}

	incident.SnoozedUntil = nil
	incident.SnoozedBy = nil
	incident.SnoozeReason = nil

	// The interval restarts from the unsnooze (spec 2026-10-12-16). Snoozing
	// acknowledged the incident, so this only schedules when the
	// acknowledgment was withdrawn in between.
	s.scheduleReminder(ctx, orgUID, incident.UID, s.clock.Now())

	event := models.NewEvent(orgUID, models.EventTypeIncidentUnsnoozed, models.ActorTypeUser)
	if via == "auto" {
		event.ActorType = models.ActorTypeSystem
	}

	event.IncidentUID = &incident.UID
	event.CheckUID = incident.OptionalCheckUID()
	event.Payload = models.JSONMap{payloadKeyVia: via, keyCheckUID: incident.CheckUID}
	// Best-effort: the check may have been deleted since the incident opened;
	// don't fail the unsnooze over a missing slug/name.
	if check, chkErr := s.db.GetCheck(ctx, orgUID, incident.CheckUID); chkErr == nil && check != nil {
		event.Payload[keyCheckSlug] = check.Slug
		event.Payload[keyCheckName] = check.Name
	}

	if actorUID != "" {
		event.ActorUID = &actorUID
	}

	if err := s.db.CreateEvent(ctx, event); err != nil {
		slog.WarnContext(ctx, "Failed to create unsnooze event",
			"incident_uid", incident.UID, "error", err)
	}

	s.rt.PublishImmediate(ctx, orgUID, incident.CheckUID, realtime.KindIncidents, realtime.KindEvents)

	return incident, nil
}

// ResolveIncidentRequest carries the parameters for ResolveIncident.
type ResolveIncidentRequest struct {
	IncidentUID string
	ActorUID    string
	Note        string
	Via         string // "web" | "slack" | "email"
	// SlackUserID / SlackUsername attribute a Slack resolve (button, modal or
	// `/solidping resolve`), exactly like the Slack acknowledgment pair.
	SlackUserID   string
	SlackUsername string
}

// ResolveIncident closes an incident manually. Idempotent: returns the
// existing incident if already resolved. If a new failure rolls in after a
// manual resolve, the existing incident-creation logic opens a fresh
// incident — manual resolutions are never reopened. Accepts the org slug.
func (s *Service) ResolveIncident(
	ctx context.Context, orgSlug string, req *ResolveIncidentRequest,
) (*models.Incident, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	return s.resolveIncidentByOrgUID(ctx, org.UID, req)
}

func (s *Service) resolveIncidentByOrgUID(
	ctx context.Context, orgUID string, req *ResolveIncidentRequest,
) (*models.Incident, error) {
	incident, err := s.db.GetIncident(ctx, orgUID, req.IncidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}

		return nil, fmt.Errorf("failed to get incident: %w", err)
	}

	if incident.State == models.IncidentStateResolved {
		return incident, nil
	}

	now := s.clock.Now()
	state := models.IncidentStateResolved
	resolutionType := models.ResolutionTypeManual
	update := models.IncidentUpdate{
		State:          &state,
		ResolvedAt:     &now,
		ResolutionType: &resolutionType,
	}
	if req.ActorUID != "" {
		update.ResolvedBy = &req.ActorUID
	}

	if err := s.db.UpdateIncident(ctx, incident.UID, &update); err != nil {
		return nil, fmt.Errorf("failed to update incident: %w", err)
	}

	incident.State = state
	incident.ResolvedAt = &now
	incident.ResolutionType = &resolutionType
	incident.ResolvedBy = update.ResolvedBy

	// Cancel pending escalation steps that haven't fired yet. Must happen
	// BEFORE emitEvent — the cancel sweep matches every pending job by
	// incidentUid, so doing it after would also drop the resolved
	// notifications we're about to queue.
	s.cancelPendingNotifications(ctx, incident.UID, nil)

	// Route through emitEvent so the channel fan-out and group-incident dedup
	// shared with auto-resolve also runs here. Without this, manual resolves
	// silently skipped notifying every channel that fired on incident open.
	payload := models.JSONMap{
		payloadKeyVia:     req.Via,
		"note":            req.Note,
		keyResolutionType: resolutionType,
		keyCheckUID:       incident.CheckUID,
	}
	// Best-effort: the check may have been deleted since the incident opened;
	// don't fail the resolve over a missing slug/name.
	if check, chkErr := s.db.GetCheck(ctx, orgUID, incident.CheckUID); chkErr == nil && check != nil {
		payload[keyCheckSlug] = check.Slug
		payload[keyCheckName] = check.Name
	}
	if req.ActorUID != "" {
		payload[payloadKeyActorUID] = req.ActorUID
	}
	if req.SlackUserID != "" {
		payload[payloadKeyAckSlackUserID] = req.SlackUserID
		payload[payloadKeyAckSlackUsername] = req.SlackUsername
	}

	if err := s.emitEvent(ctx, orgUID, models.EventTypeIncidentResolved, incident, payload); err != nil {
		slog.WarnContext(ctx, "Failed to emit resolve event",
			"incident_uid", incident.UID, "error", err)
	}

	// The automatic incidents a declared incident covered are re-evaluated
	// like rollup children (spec 2026-12-07-01, Decision 3): a recovered check
	// detaches silently, a check still failing pages now.
	if incident.IsDeclared() {
		if err := s.reEvaluateRollupChildren(ctx, incident); err != nil {
			slog.WarnContext(ctx, "Failed to re-evaluate the children of a declared incident",
				"incident_uid", incident.UID, "error", err)
		}
	}

	return incident, nil
}

// SweepUnsnooze clears expired snoozes on active incidents. Intended to be
// called by a periodic background job. Returns the number of incidents
// unsnoozed and any error from the listing query (per-incident update
// errors are logged and skipped).
func (s *Service) SweepUnsnooze(ctx context.Context) (int, error) {
	incidents, err := s.db.ListExpiredSnoozedIncidents(ctx, s.clock.Now())
	if err != nil {
		return 0, fmt.Errorf("failed to list expired snoozes: %w", err)
	}

	count := 0

	for _, inc := range incidents {
		if _, err := s.unsnoozeIncidentByOrgUID(ctx, inc.OrganizationUID, inc.UID, "", "auto"); err != nil {
			slog.WarnContext(ctx, "Failed to auto-unsnooze incident",
				"incident_uid", inc.UID, "error", err)

			continue
		}

		count++
	}

	return count, nil
}
