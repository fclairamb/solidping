package models

import (
	"strings"
	"time"

	"github.com/google/uuid"
)

// EventType represents the type of an audit event.
type EventType string

const (
	// EventTypeCheckCreated indicates a check was created.
	EventTypeCheckCreated EventType = "check.created"
	// EventTypeCheckUpdated indicates a check was updated.
	EventTypeCheckUpdated EventType = "check.updated"
	// EventTypeCheckDeleted indicates a check was deleted.
	EventTypeCheckDeleted EventType = "check.deleted"
	// EventTypeCheckHistoryReset records an admin deleting the history of a
	// check before a date (issue #1211). The reset never deletes this event.
	EventTypeCheckHistoryReset EventType = "check.history_reset"
	// EventTypeCheckTemplateVisibilityChanged records a change of who can read
	// a check template (spec 2026-12-17-32). Payload: `from` and `to`
	// (private, link or listed).
	EventTypeCheckTemplateVisibilityChanged EventType = "check.template_visibility_changed"
	// EventTypeCheckPlacementChanged records an automatically placed check
	// being moved off a region that went dark (spec 2026-09-25-06). Payload:
	// `from` and `to` region slugs and the `reason` (PlacementReason*).
	EventTypeCheckPlacementChanged EventType = "check.placement_changed"
	// EventTypeCheckBaselineCaptured records the server storing a region's
	// first change-detection baseline of a dns check (spec 2026-10-03-04).
	// Payload: `region` and `valueCount`.
	EventTypeCheckBaselineCaptured EventType = "check.baseline_captured"
	// EventTypeCheckSampleUnavailable records the server pausing a first-boot
	// sample that never succeeded on this install (spec 2026-12-16-21).
	// Payload: check_uid, check_slug, check_name, check_type,
	// first_failure_at and error (the failing result's error, cut to 500
	// characters).
	EventTypeCheckSampleUnavailable EventType = "check.sample_unavailable"
	// EventTypeCheckAIRepairAttempted records an AI repair attempt on a
	// drifting js check (spec 2026-10-03-07). The payload carries the outcome
	// and the tokens spent. The per-check and per-org repair rate limits
	// count these rows.
	EventTypeCheckAIRepairAttempted EventType = "check.ai_repair_attempted"
	// EventTypeCheckAIRepairProposed records a repair stored as a proposed
	// check version, awaiting approval.
	EventTypeCheckAIRepairProposed EventType = "check.ai_repair_proposed"
	// EventTypeCheckAIRepairApplied records a `repair: auto` candidate applied
	// as a new check version. The payload carries the diff.
	EventTypeCheckAIRepairApplied EventType = "check.ai_repair_applied"
	// EventTypeCheckAIRepairRevoked records a check flipped back from
	// `repair: auto` to `repair: propose` because a run of its repair-applied
	// script reached a host outside its repair grant (spec 2026-10-24-01).
	EventTypeCheckAIRepairRevoked EventType = "check.ai_repair_revoked"
	// EventTypeAIUsage records the tokens of one LLM call (spec
	// 2026-10-03-07). The org's daily AI token budget sums these rows.
	EventTypeAIUsage EventType = "check.ai_usage"

	// EventTypeIncidentCreated indicates an incident was created.
	EventTypeIncidentCreated EventType = "incident.created"
	// EventTypeIncidentEscalated indicates an incident was escalated.
	EventTypeIncidentEscalated EventType = "incident.escalated"
	// EventTypeIncidentEscalationFailed indicates an escalation step
	// could not be delivered (empty schedule, missing user, etc.). Soft
	// failure — subsequent steps still fire.
	EventTypeIncidentEscalationFailed EventType = "incident.escalation_failed"
	// EventTypeIncidentResolved indicates an incident was resolved.
	EventTypeIncidentResolved EventType = "incident.resolved"
	// EventTypeIncidentReopened indicates an incident was reopened after a relapse.
	EventTypeIncidentReopened EventType = "incident.reopened"
	// EventTypeIncidentReminder re-notifies the check's channels about an
	// incident that is still open and unacknowledged (spec 2026-10-12-16).
	// Notification-only: no `events` row is written, the incident_notifications
	// audit rows list each reminder.
	EventTypeIncidentReminder EventType = "incident.reminder"
	// EventTypeIncidentRolledUp indicates an already-open incident was
	// retroactively attached to a hard parent's incident and its paging
	// suppressed, because the parent confirmed AFTER it did (spec
	// 2026-08-24-15). Distinct from the silent attachment that happens at
	// incident-open time: this one changes a live incident's paging behavior
	// mid-flight, so the timeline has to say so. Never pages.
	EventTypeIncidentRolledUp EventType = "incident.rolled_up"
	// EventTypeIncidentRollupDetached indicates a suppressed child was
	// un-attached from its rollup parent because the parent resolved AND the
	// child's own check had already recovered (spec
	// 2026-08-31-07-rollup-detach-erases-attribution). paging_suppressed
	// flips false, but caused_by_incident_uid is deliberately kept — it is
	// the post-mortem record of which cascade this incident belonged to.
	// Never pages: the child never paged on the way in, so it does not page
	// on the way out either.
	EventTypeIncidentRollupDetached EventType = "incident.rollup_detached"
	// EventTypeIncidentMonitoringInterrupted records, on an OPEN incident's
	// timeline, that its check stopped producing results and went stale
	// (spec 2026-09-25-02). The payload carries `since`, the newest real
	// result before the silence. The incident deliberately stays open — no
	// data is not a recovery — and this event never pages.
	EventTypeIncidentMonitoringInterrupted EventType = "incident.monitoring_interrupted"
	// EventTypeIncidentMonitoringResumed records that results came back for a
	// stale check with an open incident. Resolution still needs a full, fresh
	// recovery window: the sweep cleared the recovery clock on the way in.
	// Never pages.
	EventTypeIncidentMonitoringResumed EventType = "incident.monitoring_resumed"
	// EventTypeIncidentComponentsChanged records, on an OPEN health-check
	// incident's timeline, that the set of failing components changed (spec
	// 2026-10-03-05). The payload carries `added`, `removed` and `failed`. It
	// never pages.
	EventTypeIncidentComponentsChanged EventType = "incident.components_changed"
	// EventTypeIncidentTargetsChanged records, on a declared incident's
	// timeline, that checks or check groups were added to or removed from what
	// it covers (spec 2026-12-07-01). The payload carries `added` and
	// `removed`. It never pages.
	EventTypeIncidentTargetsChanged EventType = "incident.targets_changed"
	// EventTypeIncidentAcknowledged indicates an incident was acknowledged.
	EventTypeIncidentAcknowledged EventType = "incident.acknowledged"
	// EventTypeIncidentUnacknowledged indicates an acknowledgment was cleared.
	EventTypeIncidentUnacknowledged EventType = "incident.unacknowledged"
	// EventTypeIncidentSnoozed indicates an incident was snoozed until a future time.
	EventTypeIncidentSnoozed EventType = "incident.snoozed"
	// EventTypeIncidentUnsnoozed indicates an incident's snooze was cleared.
	EventTypeIncidentUnsnoozed EventType = "incident.unsnoozed"
	// EventTypeIncidentComment is a free-text, user-authored comment on an
	// incident, ingested from the dashboard or a Slack thread reply. The
	// payload carries `text`, `source` (web|slack) and, for Slack-authored
	// comments, the Slack author attribution (slackUserId, slackUserName,
	// slackTeamId, slackTs). Append-only, like every other event row.
	EventTypeIncidentComment EventType = "incident.comment"
	// EventTypeIncidentPostmortemUpdated records that an incident's markdown
	// post-mortem was drafted or edited (spec 2026-11-29-04). The payload
	// carries `via` and, from Slack, the Slack author. Never pages.
	EventTypeIncidentPostmortemUpdated EventType = "incident.postmortem_updated"

	// EventTypeStatusPageIncidentPublished indicates an incident became visible
	// on a status page (spec 2026-08-19-08). It is deliberately DISTINCT from
	// EventTypeIncidentCreated: an operational incident opening and a
	// customer-visible incident being published are different facts, they
	// happen at different times (the auto-publish debounce sits between them),
	// and a great many incidents never produce the second one at all. A
	// webhook consumer must be able to subscribe to one without the other.
	EventTypeStatusPageIncidentPublished EventType = "statuspage.incident.published"
	// EventTypeStatusPageIncidentUpdated indicates a publication's public
	// title, severity, state or narrative changed.
	EventTypeStatusPageIncidentUpdated EventType = "statuspage.incident.updated"
	// EventTypeStatusPageIncidentResolved indicates a publication was closed
	// (or unpublished). The internal incident.resolved event is unchanged and
	// still fires on its own schedule.
	EventTypeStatusPageIncidentResolved EventType = "statuspage.incident.resolved"

	// EventTypeStatusSubscriberDisabled indicates a webhook/Slack status-page
	// subscription was disabled after repeated delivery failures (spec
	// 2026-08-21-07). Without it the only symptom of a broken webhook is
	// "we stopped getting notifications" — which nobody notices until an
	// incident.
	EventTypeStatusSubscriberDisabled EventType = "statuspage.subscriber.disabled"

	// EventTypeStatusPageCustomDomainDemoted indicates a status page's custom
	// domain stayed unreachable well past its grace window and stopped being
	// served (spec 2026-08-23-03). Until this existed the only symptom was a
	// customer's status page going dark, discovered — during an outage — by
	// the people the page exists to inform. Entering `grace` does NOT emit
	// this: the page is still serving there and paging for it would teach
	// operators to ignore the one that matters.
	EventTypeStatusPageCustomDomainDemoted EventType = "statuspage.custom_domain.demoted"

	// EventTypeRegionOffline tells an organization that a cloud region its
	// checks depend on went dark (spec 2026-09-25-03): assigned jobs and no
	// live worker, so the org's checks pinned only there are not running. Its
	// payload names the region, `since` (the last worker beat) and the org's
	// blind checks. Written by the per-minute region sweep, once per org per
	// outage, alongside an email to the org's owners and admins. Never pages.
	EventTypeRegionOffline EventType = "region.offline"
	// EventTypeRegionRecovered closes a region.offline: written for exactly
	// the orgs that received it, once, with the outage duration.
	EventTypeRegionRecovered EventType = "region.recovered"

	// EventTypeStatusUpdateCreated indicates a status update was created.
	EventTypeStatusUpdateCreated EventType = "status_update.created"
	// EventTypeStatusUpdateUpdated indicates a status update was modified.
	EventTypeStatusUpdateUpdated EventType = "status_update.updated"
	// EventTypeStatusUpdateDeleted indicates a status update was soft-deleted.
	EventTypeStatusUpdateDeleted EventType = "status_update.deleted"

	// EventTypeOrgActivationSignupCompleted fires once per org when its
	// initial member is created (the user who provisioned the org).
	EventTypeOrgActivationSignupCompleted EventType = "org.activation.signup_completed"
	// EventTypeOrgActivationFirstCheckCreated fires once per org the first
	// time a check is created for it.
	EventTypeOrgActivationFirstCheckCreated EventType = "org.activation.first_check_created"
	// EventTypeOrgActivationFirstResultReceived fires once per org the first
	// time a check result is recorded for it.
	EventTypeOrgActivationFirstResultReceived EventType = "org.activation.first_result_received"
	// EventTypeOrgActivationFirstNotificationConfigured fires once per org
	// the first time an integration connection is created for it.
	EventTypeOrgActivationFirstNotificationConfigured EventType = "org.activation.first_notification_configured"
	// EventTypeOrgActivationFirstIncidentPaged fires once per org the first
	// time an incident notification is dispatched for it.
	EventTypeOrgActivationFirstIncidentPaged EventType = "org.activation.first_incident_paged"

	// --- Security / configuration audit trail (spec 2026-08-21-09) -------------
	//
	// Everything below is written by internal/audit at the SERVICE layer, never
	// by HTTP middleware, so an event carries domain meaning and internal
	// callers are covered too. Payloads are redacted on the way in
	// (audit.Redact): no secrets, no password material, no token values, no
	// full config payloads — changed FIELD NAMES, safe scalar old→new values,
	// and target identity only.

	// EventTypeAuthLoginSucceeded records a successful authentication. The
	// payload carries `auth_method` — a local first factor (password / ldap /
	// passkey), a named federated connector (oidc / saml / github / …), a
	// composite 2FA form ("password+totp"), or one of the local
	// session-minting paths (invitation / registration / switch_org /
	// org_session). Never any credential.
	//
	// Emitted from auth.Service.startSession, the single point at which a
	// session row is created, so no login path can skip it.
	EventTypeAuthLoginSucceeded EventType = "auth.login_succeeded"
	// EventTypeAuthLoginFailed records a rejected authentication attempt. It is
	// a brute-force amplification vector, so it is the one event type that is
	// NOT written one-row-per-occurrence: repeats of the same (org, email, IP)
	// inside a short window fold into a single row with a `count`, and a
	// per-org hourly ceiling caps how many rows can be created at all. See
	// internal/audit/loginfailed.go.
	EventTypeAuthLoginFailed EventType = "auth.login_failed"
	// EventTypeAuthLogout records a session being ended deliberately.
	EventTypeAuthLogout EventType = "auth.logout"
	// EventTypeAuthTokenCreated records an API token or agent enrollment key
	// being minted. The payload carries the token's NAME and PREFIX only —
	// never the value, which the server itself only ever sees hashed.
	EventTypeAuthTokenCreated EventType = "auth.token_created"
	// EventTypeAuthTokenRevoked records an API token or agent key being revoked.
	EventTypeAuthTokenRevoked EventType = "auth.token_revoked"
	// EventTypeAuthTokenMisuse records a credential being presented by a party
	// it was not issued to — today, an OAuth client asking to revoke a grant
	// that belongs to a different client.
	//
	// Deliberately NOT a variant of auth.token_revoked with a `result` field:
	// auth.token_revoked must mean "a grant was revoked", full stop, or every
	// reader of the trail has to check a discriminator before believing it.
	// This is a different fact — an attempt, not an outcome — and an org
	// should be able to alert on it on its own.
	EventTypeAuthTokenMisuse EventType = "auth.token_misuse"
	// EventTypeAuthImpersonationStarted records a super admin minting a
	// short-lived token to act as another user (spec 2026-09-29-03). The actor
	// is the ADMIN; the target user, the org, the expiry and the provenance are
	// in the payload. Recorded in the TARGET's organization, so that org's
	// admins can see that someone viewed their dashboard as one of them.
	EventTypeAuthImpersonationStarted EventType = "auth.impersonation_started"
	// EventTypeAuthEmailChanged records a user's sign-in email being changed
	// (spec 2026-09-30-08), either by the user from their profile or by a super
	// admin from the system user directory. Recorded in every organization the
	// user belongs to; the payload carries the old and new address and who
	// made the change.
	EventTypeAuthEmailChanged EventType = "auth.email_changed"
	// EventTypeAuthUsernameChanged records a user setting, changing or clearing
	// their sign-in username (issue #1751). Recorded in every organization the
	// user belongs to; the payload carries the old and new name, empty when
	// unset.
	EventTypeAuthUsernameChanged EventType = "auth.username_changed"
	// EventTypeAuthPasswordReset records `solidping admin reset-password`: an
	// operator with access to the server gave the account a new password.
	// Recorded in every organization the user belongs to, with a system actor.
	EventTypeAuthPasswordReset EventType = "auth.password_reset"
	// EventTypeAuthSuperAdminChanged records the OIDC super-admin group claim
	// granting or revoking instance super admin at login (spec 2026-11-21-02).
	// Recorded in the organization the user logged into; the payload carries
	// granted (true/false), the source ("oidc") and the matching groups.
	EventTypeAuthSuperAdminChanged EventType = "auth.super_admin_changed"

	// EventTypeMemberInvited records an invitation being sent.
	EventTypeMemberInvited EventType = "member.invited"
	// EventTypeMemberJoined records a membership row being created — whether by
	// an accepted invitation or by an admin adding someone directly.
	EventTypeMemberJoined EventType = "member.joined"
	// EventTypeMemberRemoved records a membership being revoked.
	EventTypeMemberRemoved EventType = "member.removed"
	// EventTypeMemberRoleChanged records a role moving. Emitted only when the
	// role actually changed, so a no-op PATCH does not manufacture an event.
	EventTypeMemberRoleChanged EventType = "member.role_changed"

	// EventTypeIntegrationCreated records a notification integration being added.
	EventTypeIntegrationCreated EventType = "integration.created"
	// EventTypeIntegrationUpdated records an integration being edited. The
	// payload lists changed field names; credential-bearing fields are named
	// but never valued.
	EventTypeIntegrationUpdated EventType = "integration.updated"
	// EventTypeIntegrationDeleted records an integration being removed.
	EventTypeIntegrationDeleted EventType = "integration.deleted"

	// EventTypeIntegrationAuditStreamEnabled records a stream being enabled.
	// Payload: integration_type, categories.
	EventTypeIntegrationAuditStreamEnabled EventType = "integration.audit_stream.enabled"
	// EventTypeIntegrationAuditStreamUpdated records the categories of a
	// stream changing. Payload: categories_added, categories_removed.
	EventTypeIntegrationAuditStreamUpdated EventType = "integration.audit_stream.updated"
	// EventTypeIntegrationAuditStreamDisabled records a stream being turned
	// off. It is the last event the receiver gets. Payload: integration_type.
	EventTypeIntegrationAuditStreamDisabled EventType = "integration.audit_stream.disabled"
	// EventTypeIntegrationAuditStreamSkipped records events that were not
	// delivered: an admin skip or the retention horizon. Payload: reason
	// (admin, retention), from, to, skipped_count (capped at 10000).
	EventTypeIntegrationAuditStreamSkipped EventType = "integration.audit_stream.skipped"
	// EventTypeIntegrationAuditStreamFailing records that the org's admins
	// were told a stream has been failing for an hour (or reminded). Payload:
	// integration_type, failing_since, consecutive_failures, last_error,
	// last_error_status, pending_count (capped at 1000), reminder.
	EventTypeIntegrationAuditStreamFailing EventType = "integration.audit_stream.failing"
	// EventTypeIntegrationAuditStreamRecovered records the first delivery
	// after a failing notice. Payload: integration_type, failing_since,
	// recovered_at, outage_seconds.
	EventTypeIntegrationAuditStreamRecovered EventType = "integration.audit_stream.recovered"

	// EventTypeEscalationPolicyCreated records an escalation policy being added.
	EventTypeEscalationPolicyCreated EventType = "escalation_policy.created"
	// EventTypeEscalationPolicyUpdated records an escalation policy being edited.
	EventTypeEscalationPolicyUpdated EventType = "escalation_policy.updated"
	// EventTypeEscalationPolicyDeleted records an escalation policy being removed.
	EventTypeEscalationPolicyDeleted EventType = "escalation_policy.deleted"

	// EventTypeOnCallScheduleCreated records an on-call schedule being added.
	EventTypeOnCallScheduleCreated EventType = "oncall_schedule.created"
	// EventTypeOnCallScheduleUpdated records an on-call schedule being edited.
	EventTypeOnCallScheduleUpdated EventType = "oncall_schedule.updated"
	// EventTypeOnCallScheduleDeleted records an on-call schedule being removed.
	EventTypeOnCallScheduleDeleted EventType = "oncall_schedule.deleted"

	// EventTypeStatusPageCreated records a status page being added. Distinct
	// from the statuspage.incident.* family, which is about what a page
	// PUBLISHES rather than about the page's own configuration.
	EventTypeStatusPageCreated EventType = "status_page.created"
	// EventTypeStatusPageUpdated records a status page's configuration changing.
	EventTypeStatusPageUpdated EventType = "status_page.updated"
	// EventTypeStatusPageDeleted records a status page being removed.
	EventTypeStatusPageDeleted EventType = "status_page.deleted"

	// EventTypeMaintenanceWindowCreated records a maintenance window being added.
	EventTypeMaintenanceWindowCreated EventType = "maintenance_window.created"
	// EventTypeMaintenanceWindowUpdated records a maintenance window being edited.
	EventTypeMaintenanceWindowUpdated EventType = "maintenance_window.updated"
	// EventTypeMaintenanceWindowDeleted records a maintenance window being removed.
	EventTypeMaintenanceWindowDeleted EventType = "maintenance_window.deleted"

	// EventTypeTeamCreated records a team being added (spec 2026-12-08-03).
	EventTypeTeamCreated EventType = "team.created"
	// EventTypeTeamUpdated records a team being renamed or described.
	EventTypeTeamUpdated EventType = "team.updated"
	// EventTypeTeamDeleted records a team being removed, with its members and links.
	EventTypeTeamDeleted EventType = "team.deleted"
	// EventTypeTeamMembersChanged records a member being added to or removed from a team.
	EventTypeTeamMembersChanged EventType = "team.members_changed"
	// EventTypeTeamLinksChanged records a team's right on an entity being set or removed.
	EventTypeTeamLinksChanged EventType = "team.links_changed"

	// EventTypeKnowledgeCreated records a context or note being written (spec 2026-12-11-11).
	EventTypeKnowledgeCreated EventType = "knowledge.created"
	// EventTypeKnowledgeUpdated records a context or note being changed.
	EventTypeKnowledgeUpdated EventType = "knowledge.updated"
	// EventTypeKnowledgeArchived records a note or context being archived.
	EventTypeKnowledgeArchived EventType = "knowledge.archived"
	// EventTypeKnowledgeDeleted records a context or note being deleted.
	EventTypeKnowledgeDeleted EventType = "knowledge.deleted"
	// EventTypeKnowledgeReverted records a context or note being put back to an earlier version.
	EventTypeKnowledgeReverted EventType = "knowledge.reverted"
	// EventTypeKnowledgeValidated records a human validating a note an AI
	// agent wrote (spec 2026-12-11-12).
	EventTypeKnowledgeValidated EventType = "knowledge.validated"

	// EventTypeConfigApplied records a config-as-code apply. The payload holds
	// the SUMMARY COUNTS (created / updated / deleted / unmanaged) and the
	// manifest name — deliberately never the manifest body, which routinely
	// carries secret references.
	EventTypeConfigApplied EventType = "config.applied"
	// EventTypeOrgSettingsUpdated records an organization-level setting change,
	// as a list of changed field names plus safe scalar values.
	EventTypeOrgSettingsUpdated EventType = "org.settings_updated"
	// EventTypeOrgTwoFactorRequirementEnabled records an admin turning on the
	// org's two-factor requirement (spec 2026-12-13-10). Payload: actorUid and
	// membersWithoutTwoFactor (how many members it blocks until they enroll).
	EventTypeOrgTwoFactorRequirementEnabled EventType = "org.two_factor_requirement.enabled"
	// EventTypeOrgTwoFactorRequirementDisabled records it being turned off.
	EventTypeOrgTwoFactorRequirementDisabled EventType = "org.two_factor_requirement.disabled"
	// EventTypeOrgAuditRetentionChanged records an owner changing the org's
	// audit retention (spec 2026-12-16-32). Payload: from_days, to_days (the
	// effective retention before and after) and source (organization or
	// server, after the change).
	EventTypeOrgAuditRetentionChanged EventType = "org.audit_retention.changed"
	// EventTypeOrgAccessReviewCompleted records an admin marking the periodic
	// access review done (spec 2026-12-13-11). Payload: reviewerUid,
	// memberCount, membersWithoutTwoFactor, activeTokens and the optional note.
	EventTypeOrgAccessReviewCompleted EventType = "org.access_review.completed"
	// EventTypeOrgAuditLogExported records a member exporting the audit log as
	// a CSV or NDJSON file (spec 2026-12-13-12). Recorded when the export
	// starts. Payload: format, since, until and the filters given.
	EventTypeOrgAuditLogExported EventType = "org.audit_log.exported"
	// EventTypeOrgEvidencePackGenerated records an admin downloading the
	// evidence pack of a period (spec 2026-12-13-12). Payload: from, to and the
	// SHA-256 of every file of the pack but the manifest (never the content).
	EventTypeOrgEvidencePackGenerated EventType = "org.evidence_pack.generated"

	// EventTypeAgentConnected records one of the org's private-location agents
	// opening its connection (spec 2026-09-25-05). Target is the agent; the
	// payload carries its `region`.
	EventTypeAgentConnected EventType = "agent.connected"
	// EventTypeAgentDisconnected records one of the org's private-location
	// agents losing its connection, with the `reason` (see
	// AgentDisconnectReason*) and its `region`. Written best effort when the
	// socket closes: before it, a disconnect left no trace at all and
	// last_seen_at simply stopped moving.
	EventTypeAgentDisconnected EventType = "agent.disconnected"
	// EventTypeAgentOutdated tells an organization that one of its
	// private-location agents runs an older build than the server and is not
	// upgrading on its own (spec 2026-11-26-03): it predates the rolling
	// upgrade, or has stayed drifted for 72 h. Payload: `agent`, `version`,
	// `server_version`, `legacy`. Written once per agent and server version,
	// alongside an email to the org's owners and admins. Never pages.
	EventTypeAgentOutdated EventType = "agent.outdated"
	// EventTypeSigningKeyRotated records a super admin rotating the JWT signing
	// key (spec 2026-12-20-02). Payload: `kid` (the new key), `trigger`.
	EventTypeSigningKeyRotated EventType = "auth.signing_key_rotated"
	// EventTypeSigningKeyRevoked records a super admin revoking a signing key:
	// every session and link it signed stopped working. Payload: `kid`.
	EventTypeSigningKeyRevoked EventType = "auth.signing_key_revoked"
	// EventTypeAgentSealingKeyRotated records one of the org's agents
	// replacing its sealing key (issue #1177 part B), proven by possession of
	// both keys. Target is the agent; payload: `old_fingerprint`,
	// `new_fingerprint` and `trigger` (AgentRotationTrigger*).
	EventTypeAgentSealingKeyRotated EventType = "agent.sealing_key_rotated"
	// EventTypeAgentOutOfSync records an active agent left without a hybrid
	// sealing key when its private region switched to hybrid keys (issue
	// #1177 part C): it receives no new sealed checks until it registers
	// one. Target is the agent; payload: `region`.
	EventTypeAgentOutOfSync EventType = "agent.out_of_sync"
	// EventTypePrivateRegionSealingSwitched records a per-agent private
	// region switching from classic to hybrid sealing keys (issue #1177 part
	// C). Target is the region; payload: `region`, `switched` and
	// `out_of_sync` (agent names) and `reason`.
	EventTypePrivateRegionSealingSwitched EventType = "private_region.sealing_switched"

	// EventTypeDiscoveryScanStarted records a discovery scan being started
	// (spec 2026-10-22-04). The payload carries scan_type, region, cidr_count,
	// cidrs (first 32), address_count and port_count; the agents' daily address
	// quota sums address_count over the region-bound ones.
	EventTypeDiscoveryScanStarted EventType = "discovery.scan_started"
	// EventTypeDiscoveryScanCanceled records a discovery scan being canceled.
	EventTypeDiscoveryScanCanceled EventType = "discovery.scan_canceled"
	// EventTypeDiscoveryChunkRefused records an agent refusing a discovery
	// chunk (not allowed, disabled, egress refused, invalid), at most once per
	// scan and agent. System actor; target is the agent.
	EventTypeDiscoveryChunkRefused EventType = "discovery.chunk_refused"
)

// check.placement_changed payload keys and reasons (spec 2026-09-25-06).
const (
	// PlacementEventPayloadFrom is the region the check was moved off.
	PlacementEventPayloadFrom = "from"
	// PlacementEventPayloadTo is the region the check was moved to.
	PlacementEventPayloadTo = "to"
	// PlacementEventPayloadReason is why it moved.
	PlacementEventPayloadReason = "reason"

	// PlacementReasonRegionOffline: the region went dark (no live worker).
	PlacementReasonRegionOffline = "region_offline"
)

// Agent connection event payload keys and disconnect reasons (spec
// 2026-09-25-05).
const (
	// AgentEventPayloadRegion is the private region (`@<slug>`) of the agent.
	AgentEventPayloadRegion = "region"
	// AgentEventPayloadReason is why the connection closed.
	AgentEventPayloadReason = "reason"
	// AgentEventPayloadConnectionID identifies one connection: its
	// agent.connected and agent.disconnected events carry the same value.
	AgentEventPayloadConnectionID = "connection_id"

	// AgentDisconnectReasonPingTimeout: the agent stopped answering keepalive
	// pings (host down, network cut).
	AgentDisconnectReasonPingTimeout = "ping_timeout"
	// AgentDisconnectReasonRevoked: the agent was revoked while connected.
	AgentDisconnectReasonRevoked = "revoked"
	// AgentDisconnectReasonServerShutdown: this server stopped; the agent
	// reconnects to another replica or after the restart.
	AgentDisconnectReasonServerShutdown = "server_shutdown"
	// AgentDisconnectReasonError: the socket failed or the agent closed it
	// (process stopped, protocol error).
	AgentDisconnectReasonError = "error"
)

// Payload keys and triggers of agent.sealing_key_rotated (issue #1177 part B).
const (
	// AgentEventPayloadOldFingerprint is the fingerprint of the replaced key.
	AgentEventPayloadOldFingerprint = "old_fingerprint"
	// AgentEventPayloadNewFingerprint is the fingerprint of the new key.
	AgentEventPayloadNewFingerprint = "new_fingerprint"
	// AgentEventPayloadTrigger is what started the rotation.
	AgentEventPayloadTrigger = "trigger"

	// AgentRotationTriggerAdmin: an org admin asked for it (API, dash0).
	AgentRotationTriggerAdmin = "admin"
	// AgentRotationTriggerAgent: the agent started it at connect (a crashed
	// rotation, or an identity from `solidping agent keys rotate`).
	AgentRotationTriggerAgent = "agent"
	// AgentRotationTriggerConversion: the switch to hybrid keys (part C).
	AgentRotationTriggerConversion = "conversion"
)

// ActorType represents who triggered an event.
type ActorType string

const (
	// ActorTypeSystem indicates the event was triggered by the system.
	ActorTypeSystem ActorType = "system"
	// ActorTypeUser indicates the event was triggered by a user.
	ActorTypeUser ActorType = "user"
	// ActorTypeAPIToken indicates the event was triggered through a personal
	// access token or agent key rather than an interactive session. ActorUID
	// still names the owning user when one is known.
	ActorTypeAPIToken ActorType = "api_token"
	// ActorTypeService indicates the event was triggered by another trusted
	// service (a signed service-to-service call, e.g. the billing service).
	ActorTypeService ActorType = "service"
	// ActorTypeAgent indicates the event was written with the credential of an
	// AI agent (A2A) integration; ActorUID names its service-account user
	// (spec 2026-12-11-12).
	ActorTypeAgent ActorType = "agent"
)

// IsValid reports whether the actor type is one the schema accepts. The
// events.actor_type check constraint enumerates exactly these five values, so
// an unknown value must never reach an INSERT.
func (a ActorType) IsValid() bool {
	switch a {
	case ActorTypeSystem, ActorTypeUser, ActorTypeAPIToken, ActorTypeService, ActorTypeAgent:
		return true
	default:
		return false
	}
}

// Event represents an audit log entry.
type Event struct {
	UID             string    `bun:"uid,pk,type:varchar(36)"`
	OrganizationUID string    `bun:"organization_uid,notnull"`
	IncidentUID     *string   `bun:"incident_uid"`
	CheckUID        *string   `bun:"check_uid"`
	JobUID          *string   `bun:"job_uid"`
	EventType       EventType `bun:"event_type,notnull"`
	ActorType       ActorType `bun:"actor_type,notnull"`
	// ActorUID is the acting user's UID — this column IS the spec's
	// `actor_user_uid` (2026-08-21-09). It predates that spec as an FK to
	// users(uid); a second column of the same meaning would only create a
	// split brain, so the API exposes it under the `actorUserUid` parameter
	// name while the column keeps its original name.
	ActorUID *string `bun:"actor_uid"`
	Payload  JSONMap `bun:"payload,type:jsonb,nullzero"`
	// SourceIP is the client address the action came from, when the request
	// had one and audit.capture_ip is on. Nil for system-originated events and
	// for deployments that turned IP capture off for GDPR reasons.
	SourceIP *string `bun:"source_ip"`
	// UserAgent is the raw User-Agent header, truncated. Nil when absent.
	UserAgent *string   `bun:"user_agent"`
	CreatedAt time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// NewEvent creates a new event with generated UID.
func NewEvent(orgUID string, eventType EventType, actorType ActorType) *Event {
	return &Event{
		UID:             uuid.New().String(),
		OrganizationUID: orgUID,
		EventType:       eventType,
		ActorType:       actorType,
		Payload:         make(JSONMap),
		CreatedAt:       time.Now(),
	}
}

// ListEventsFilter provides filtering options for listing events.
type ListEventsFilter struct {
	OrganizationUID string      // Required: organization scope
	IncidentUID     *string     // Optional: filter by incident UID
	CheckUID        *string     // Optional: filter by check UID
	EventTypes      []EventType // Optional: filter by exact event types
	// EventTypePrefixes filters by event-type FAMILY: "auth" matches every
	// auth.* type. Combined with EventTypes as an OR (either predicate may
	// admit a row); empty means "no family restriction".
	EventTypePrefixes []string
	// ExcludeEventTypePrefixes hides whole families. This is the server-side
	// half of "auth events are admin-only": a non-admin caller always carries
	// ExcludeEventTypePrefixes=["auth"], so neither an unfiltered listing nor
	// an explicit ?type=auth can leak them.
	ExcludeEventTypePrefixes []string
	// OwnFailedLoginEmail carves ONE exception out of ExcludeEventTypePrefixes:
	// the auth.login_failed rows whose payload email matches it
	// (case-insensitively). It is how a member sees the failed sign-ins
	// against their own account and nobody else's (solidping-business#59).
	//
	// It is an OR-branch of the exclusion, inside the same AND group, so every
	// other predicate (type, actor, target…) still narrows it and none can
	// widen it. Ignored when ExcludeEventTypePrefixes is empty: there is
	// nothing to carve out of.
	OwnFailedLoginEmail string
	ActorType           *ActorType // Optional: filter by actor type
	// ActorUID filters to the events one user caused (API: actorUserUid).
	ActorUID *string
	// TargetUID filters to the events about one object, matched against the
	// payload's target_uid. Stored in JSON rather than a column because the
	// target is polymorphic (a check, a policy, a token, a member…), so this
	// is a payload predicate rather than an indexed one.
	TargetUID *string
	// TargetType filters to one kind of object ("integration", "member", …).
	TargetType *string
	// TargetSearch is the operator-facing free-text target filter: it matches
	// an exact target_uid OR a case-insensitive substring of the target_name
	// captured on the event.
	//
	// Both halves, because an operator has one box and two things they might
	// paste into it — the UID from a URL, or the name they remember. A
	// UID-only filter behind a box labeled "name or UID" is a promise the
	// query silently breaks.
	TargetSearch *string
	// SourceIP filters to the events that came from one client address.
	//
	// ADMIN-ONLY at the service layer, for the same reason the column is
	// withheld from non-admins: without that gate a viewer who cannot SEE the
	// addresses could still use this filter as an oracle — ask for an IP, get
	// a non-empty page, and you have confirmed a colleague was working from
	// it. A withheld column plus an open filter is not a gate.
	SourceIP *string
	Since    *time.Time // Optional: events created after this time
	Until    *time.Time // Optional: events created before this time

	// Cursor-based pagination
	CursorTimestamp *time.Time // Optional: events with created_at < this timestamp
	CursorUID       *string    // Optional: for same timestamp, events with UID < this

	// Ascending lists oldest first on (created_at, uid); the cursor then means
	// "strictly after" and the comparisons flip.
	Ascending bool
	// SettledBefore only admits events created before this instant (forward
	// listings hold back rows that may still be committed out of order).
	SettledBefore *time.Time

	// UIDs restricts the listing to these event uids (an audit stream
	// re-reading the failed sign-ins it delivered).
	UIDs []string
	// ExcludeEventTypes hides exact types, ANDed on top of every include
	// predicate like ExcludeEventTypePrefixes.
	ExcludeEventTypes []EventType
	// AlsoTargetUID / AlsoTargetEventTypes add one OR-branch to the type
	// include group: the rows of these types whose payload target_uid is
	// AlsoTargetUID. It is how an audit stream always carries the events
	// about its own integration, whatever its selected categories.
	AlsoTargetUID        string
	AlsoTargetEventTypes []EventType

	// AcrossOrganizations drops the organization predicate: the forward read
	// of a server-wide audit stream (spec 2026-12-16-07). Only
	// ListEventsAcrossOrganizations sets it; every other caller is scoped by
	// OrganizationUID.
	AcrossOrganizations bool

	Limit int // Optional: pagination limit
}

// EventTypeLikeEscape is the escape character the event-type family predicates
// pair with LIKE. It must be spelled the same way in every dialect's query.
const EventTypeLikeEscape = `\`

// EventTypeLikePattern turns a family prefix ("auth", or "auth." — both are
// accepted) into the SQL LIKE pattern matching every type in that family.
//
// The escaping is not paranoia: real family names contain `_`, which LIKE
// treats as "any single character". Without it, a filter on
// "oncall_schedule" would also admit a hypothetical "oncallXschedule.*"
// family, and the *exclusion* used to hide auth events from non-admins would
// be the dangerous direction of the same bug.
func EventTypeLikePattern(prefix string) string {
	trimmed := strings.TrimSuffix(prefix, ".")
	escaped := strings.NewReplacer(`\`, `\\`, "_", `\_`, "%", `\%`).Replace(trimmed)

	return escaped + ".%"
}

// LikeContainsPattern builds the SQL LIKE pattern matching any value that
// CONTAINS the given text, escaping the LIKE metacharacters so a user typing
// "100%" or "check_1" searches for those characters rather than for a
// wildcard. Pair it with EventTypeLikeEscape.
func LikeContainsPattern(value string) string {
	escaped := strings.NewReplacer(`\`, `\\`, "_", `\_`, "%", `\%`).Replace(value)

	return "%" + escaped + "%"
}
