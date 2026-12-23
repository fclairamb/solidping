import { readFileSync } from "node:fs";
import { join } from "node:path";
import { beforeAll, describe, expect, it } from "vitest";
import i18next, { type TFunction } from "i18next";
import { Plug, Unplug } from "lucide-react";

import {
  EVENT_TYPE_MARKS,
  EVENT_TYPE_REGISTRY,
  getEscalatedDetail,
  getEventAgentConnectionId,
  getEventAgentName,
  getEventAgentRegion,
  getEventDisconnectReason,
  getEventFailedLogin,
  getEventEmoji,
  getEventIntegration,
  getEventLabel,
  getEventPublication,
  getEventLucideIcon,
  getEventRegionName,
  getEventSampleError,
  getEventTone,
  getCommentSource,
} from "@/components/dashboard/event-display";

describe("getCommentSource", () => {
  it("preserves Discord as a comment source", () => {
    expect(getCommentSource({ payload: { source: "discord" } })).toBe("discord");
  });
});

import eventsEn from "@/locales/en/events.json";
import eventsFr from "@/locales/fr/events.json";
import eventsDe from "@/locales/de/events.json";
import eventsEs from "@/locales/es/events.json";

// A REAL i18next instance (not a hand-rolled dotted-key resolver) backed by
// the actual events.json bundle. This matters because every EventType*
// constant contains its own dots (e.g. "status_update.deleted",
// "org.activation.signup_completed"), and i18next's key resolution for
// `types.${eventType}` — namespace "events", flat key "status_update.deleted"
// inside "types" — is NOT what a naive `key.split(".")` walk would produce.
// Only the real library reproduces what getEventLabel actually gets at
// runtime.
let t: TFunction;

beforeAll(async () => {
  const instance = i18next.createInstance();
  await instance.init({
    lng: "en",
    resources: { en: { events: eventsEn } },
    interpolation: { escapeValue: false },
  });
  t = instance.getFixedT("en", "events");
});

// EVENT_GO_PATH resolves server/internal/db/models/event.go from THIS test
// file's own location, so it works both from the repo root and from
// web/dash0 (vitest's cwd). event-display.test.ts lives at
// web/dash0/src/components/dashboard/ — five levels below the repo root.
const EVENT_GO_PATH = join(
  import.meta.dirname,
  "../../../../..",
  "server/internal/db/models/event.go",
);

// parseBackendEventTypes extracts every `EventTypeXxx EventType = "..."`
// constant value from the REAL Go source at test time — deliberately NOT a
// list copied into this file, which would go stale silently. This is the
// actual guard the spec asked for: add a new EventType* constant to
// event.go and it flows into this suite automatically, with no hand-edit
// required on the frontend side.
function parseBackendEventTypes(): string[] {
  const source = readFileSync(EVENT_GO_PATH, "utf-8");
  const matches = source.matchAll(/EventType\w+\s+EventType\s*=\s*"([^"]+)"/g);
  return [...matches].map((m) => m[1]);
}

const BACKEND_EVENT_TYPES = parseBackendEventTypes();

// Event types that intentionally have NO EVENT_TYPE_REGISTRY entry — the
// family fallback rules in getEventTone/getEventIcon cover them (a tone and
// a lucide icon, no specific emoji), which is an accepted, documented
// outcome for these. Every backend constant must be either registered here
// with a reason, or present in EVENT_TYPE_REGISTRY — see the "every backend
// event type is accounted for" test below, which is what actually enforces
// this and fails with the offending constant's name when neither holds.
const INTENTIONALLY_UNMAPPED: Record<string, string> = {
  "check.created": "configuration change — family fallback (blue) is enough",
  "check.updated": "configuration change — family fallback (blue) is enough",
  "check.deleted": "configuration change — family fallback (blue) is enough",
  "incident.unsnoozed": "minor lifecycle event — amber family fallback is enough",
  "incident.rolled_up":
    "retroactive dependency rollup (spec 2026-08-24-15) — amber incident family fallback is enough; it is a suppression notice on the child's timeline, not a page",
  "incident.rollup_detached":
    "rollup detach, the un-suppression counterpart to rolled_up (spec 2026-08-31-07) — amber incident family fallback is enough; it is a timeline record, not a page",
  "incident.monitoring_interrupted":
    "timeline record that the check went stale ('No data') while its incident stays open (spec 2026-09-25-02) — never pages; the incident family fallback is enough",
  "incident.monitoring_resumed":
    "timeline record that results came back for a stale check with an open incident (spec 2026-09-25-02) — never pages; the incident family fallback is enough",
  "incident.reminder":
    "notification-only event (spec 2026-10-12-16) — the incident_reminder job writes no events row, the incident_notifications audit lists each reminder; the incident family fallback is enough",
  "incident.components_changed":
    "timeline record that the failing components of an open health incident changed (spec 2026-10-03-05) — never pages; the incident family fallback is enough",
  "status_update.created": "status-page activity — family fallback (blue) is enough",
  "status_update.updated": "status-page activity — family fallback (blue) is enough",
  "status_update.deleted": "status-page activity — family fallback (blue) is enough",
  "org.activation.signup_completed": "onboarding milestone — family fallback (violet) is enough",
  "org.activation.first_check_created": "onboarding milestone — family fallback (violet) is enough",
  "org.activation.first_result_received": "onboarding milestone — family fallback (violet) is enough",
  "org.activation.first_notification_configured":
    "onboarding milestone — family fallback (violet) is enough",
  "org.activation.first_incident_paged": "onboarding milestone — family fallback (violet) is enough",
  // Security/configuration audit trail (spec 2026-08-21-09). Only the auth
  // family carries an explicit emoji identity (see EVENT_TYPE_REGISTRY); the
  // rest ride the family fallbacks getEventTone/getEventIcon gained in the
  // same change — violet + Users for membership, blue + Settings for every
  // configuration family. Each still has a translated label in all four
  // locales, which is what the label guard above enforces.
  "member.invited": "membership change — violet family fallback is enough",
  "member.joined": "membership change — violet family fallback is enough",
  "member.removed": "membership change — violet family fallback is enough",
  "member.role_changed": "membership change — violet family fallback is enough",
  "integration.created": "configuration change — blue family fallback is enough",
  "integration.updated": "configuration change — blue family fallback is enough",
  "integration.deleted": "configuration change — blue family fallback is enough",
  "escalation_policy.created": "configuration change — blue family fallback is enough",
  "escalation_policy.updated": "configuration change — blue family fallback is enough",
  "escalation_policy.deleted": "configuration change — blue family fallback is enough",
  "oncall_schedule.created": "configuration change — blue family fallback is enough",
  "oncall_schedule.updated": "configuration change — blue family fallback is enough",
  "oncall_schedule.deleted": "configuration change — blue family fallback is enough",
  "status_page.created": "configuration change — blue family fallback is enough",
  "status_page.updated": "configuration change — blue family fallback is enough",
  "status_page.deleted": "configuration change — blue family fallback is enough",
  "maintenance_window.created": "configuration change — blue family fallback is enough",
  "maintenance_window.updated": "configuration change — blue family fallback is enough",
  "maintenance_window.deleted": "configuration change — blue family fallback is enough",
  "team.created": "configuration change — blue family fallback is enough",
  "team.updated": "configuration change — blue family fallback is enough",
  "team.deleted": "configuration change — blue family fallback is enough",
  "team.members_changed": "configuration change — blue family fallback is enough",
  "team.links_changed": "configuration change — blue family fallback is enough",
  "knowledge.created": "operator knowledge change (spec 2026-12-11-11) — blue family fallback is enough",
  "knowledge.updated": "operator knowledge change (spec 2026-12-11-11) — blue family fallback is enough",
  "knowledge.archived": "operator knowledge change (spec 2026-12-11-11) — blue family fallback is enough",
  "knowledge.deleted": "operator knowledge change (spec 2026-12-11-11) — blue family fallback is enough",
  "knowledge.reverted": "operator knowledge change (spec 2026-12-11-11) — blue family fallback is enough",
  "knowledge.validated": "agent note validated (spec 2026-12-11-12) — blue family fallback is enough",
  "integration.audit_stream.enabled": "audit stream configuration (spec 2026-12-16-02) — blue family fallback is enough",
  "integration.audit_stream.updated": "audit stream configuration (spec 2026-12-16-02) — blue family fallback is enough",
  "integration.audit_stream.disabled": "audit stream configuration (spec 2026-12-16-02) — blue family fallback is enough",
  "integration.audit_stream.skipped": "audit stream configuration (spec 2026-12-16-02) — blue family fallback is enough",
  "config.applied": "configuration change — blue family fallback is enough",
  "org.settings_updated": "configuration change — blue family fallback is enough",
};

describe("parseBackendEventTypes (positive control)", () => {
  // Guards against the regex silently matching nothing (a vacuously-passing
  // guard is worse than no guard — it would look green forever).
  it("actually found constants in event.go", () => {
    expect(BACKEND_EVENT_TYPES.length).toBeGreaterThan(15);
  });

  it("found known constants by their string value", () => {
    expect(BACKEND_EVENT_TYPES).toContain("incident.created");
    expect(BACKEND_EVENT_TYPES).toContain("incident.resolved");
    expect(BACKEND_EVENT_TYPES).toContain("check.created");
  });
});

describe("dash0 has an identity for every backend event type", () => {
  it.each(BACKEND_EVENT_TYPES)(
    "%s resolves to a real translated label, not the raw code",
    (eventType) => {
      // getEventLabel falls back to the raw eventType (via defaultValue) when
      // no translation key exists — that silent fallback is exactly what a
      // new event type shipping without an identity would look like.
      const label = getEventLabel(eventType, t);
      expect(label).not.toBe(eventType);
      expect(label.length).toBeGreaterThan(0);
    },
  );

  it.each(BACKEND_EVENT_TYPES)(
    "%s resolves a tone class without throwing",
    (eventType) => {
      expect(() => getEventTone(eventType)).not.toThrow();
    },
  );

  it("every backend event type is either registered or explicitly, intentionally unmapped", () => {
    const unaccounted = BACKEND_EVENT_TYPES.filter(
      (eventType) =>
        !(eventType in EVENT_TYPE_REGISTRY) &&
        !(eventType in INTENTIONALLY_UNMAPPED),
    );

    expect(
      unaccounted,
      `event.go defines ${unaccounted.join(", ")} with no dash0 identity: ` +
        `add it to EVENT_TYPE_REGISTRY in event-display.tsx (give it an ` +
        `emoji+tone), or to INTENTIONALLY_UNMAPPED in this test with a ` +
        `one-line reason the family fallback is enough.`,
    ).toEqual([]);
  });
});

// The binding emoji picks from the spec's "Resolved open questions"
// (2026-08-15-02) — exactly one emoji per event type, product-wide, matching
// server/internal/notifications/msteamsbot.go, slack.go and
// server/internal/integrations/telegram/message.go. `incident.comment` joined
// the list when comments started fanning out through the notification
// pipeline: its 💬 is `commentEmoji` in server/internal/notifications/comment.go,
// which names this registry as the other half of the pairing.
describe("EVENT_TYPE_REGISTRY pins the binding emoji per event type", () => {
  const BINDING_PAIRS: [string, string][] = [
    ["incident.created", "🔴"],
    ["incident.reopened", "🔁"],
    ["incident.escalated", "⚠️"],
    ["incident.escalation_failed", "❌"],
    ["incident.resolved", "🟢"],
    ["incident.acknowledged", "✅"],
    ["incident.unacknowledged", "↩️"],
    ["incident.snoozed", "💤"],
    ["incident.comment", "💬"],
    // Dashboard-only, like the status-page set below (spec 2026-11-29-04).
    ["incident.postmortem_updated", "🗒️"],
    ["incident.targets_changed", "🎯"],
    // Status-page publication lifecycle (spec 2026-08-19-08). Unlike the
    // incident.* pairs above these have NO backend chat-integration
    // counterpart to stay aligned with — publication events fan out to
    // `webhook` connections only (see incidentpublications/webhooks.go), and
    // the chat integrations deliberately stay on the internal incident.*
    // lifecycle. So dash0 is the sole owner of this pairing.
    ["statuspage.incident.published", "📣"],
    ["statuspage.incident.updated", "📝"],
    ["statuspage.incident.resolved", "📗"],
    // Delivery circuit breaker (spec 2026-08-21-07). Same ownership story as
    // the three above: no backend chat integration hand-authors a message for
    // this type, so dash0 is the sole owner of the pairing.
    ["statuspage.subscriber.disabled", "🔇"],
    // Custom-domain hard demotion (spec 2026-08-23-03). Same ownership story:
    // the demotion alert is delivered as an audit event plus operator email,
    // not through a chat integration, so dash0 owns the pairing outright.
    ["statuspage.custom_domain.demoted", "🌐"],
    // Region outage notices (spec 2026-09-25-03). Delivered as an audit event
    // plus an email to owners/admins, never through a chat integration, so
    // dash0 owns the pairing outright.
    ["region.offline", "📴"],
    ["region.recovered", "📶"],
    // Audit stream failing / recovered notices (spec 2026-12-16-04): an audit
    // event plus an email to owners/admins, never a chat message, so dash0
    // owns the pairing. The SIEM's mailbox stays empty, then fills again.
    ["integration.audit_stream.failing", "📭"],
    ["integration.audit_stream.recovered", "📬"],
    // Automatic re-placement (spec 2026-09-25-06): an audit/timeline event
    // only, never sent through a chat integration, so dash0 owns the pairing.
    ["check.placement_changed", "🔀"],
    // DNS baseline capture (spec 2026-10-03-04): timeline only, dash0 owns it.
    ["check.baseline_captured", "📌"],
    ["check.sample_unavailable", "⏸️"],
    // History reset (issue #1211): an audit/timeline event only.
    ["check.history_reset", "🧹"],
    // A template's visibility (spec 2026-12-17-32): an audit event only.
    ["check.template_visibility_changed", "🔗"],
    // AI-authored js checks (spec 2026-10-03-07): timeline only, dash0 owns it.
    ["check.ai_repair_attempted", "🤖"],
    ["check.ai_repair_proposed", "📝"],
    ["check.ai_repair_applied", "🛠️"],
    ["check.ai_repair_revoked", "🚫"],
    ["check.ai_usage", "🧮"],
    // Private-location agent connections (spec 2026-09-25-05). Recorded as
    // audit events only, never sent through a chat integration, so dash0 owns
    // the pairing outright.
    ["agent.connected", "🔌"],
    ["agent.disconnected", "🪫"],
    ["agent.outdated", "⏳"],
    ["agent.sealing_key_rotated", "🗝️"],
    ["agent.out_of_sync", "⏳"],
    ["private_region.sealing_switched", "🗝️"],
    // Discovery scans (spec 2026-10-22-05).
    ["discovery.scan_started", "📡"],
    ["discovery.scan_canceled", "🛑"],
    ["discovery.chunk_refused", "🚧"],
    // Security audit trail (spec 2026-08-21-09). Same ownership story again:
    // no backend chat integration hand-authors a message for an auth event, so
    // dash0 owns the pairing outright. The five are pinned because they must
    // stay distinguishable from each other AND from every emoji above — a
    // failed login that renders like a resolved incident is worse than one
    // with no emoji at all.
    ["auth.login_succeeded", "🔓"],
    ["auth.login_failed", "⛔"],
    ["auth.logout", "🚪"],
    ["auth.token_created", "🔑"],
    ["auth.token_revoked", "🔒"],
    ["auth.token_misuse", "🚨"],
    // Super-admin impersonation (spec 2026-09-29-03).
    ["auth.impersonation_started", "🎭"],
    // Sign-in email change (spec 2026-09-30-08).
    ["auth.email_changed", "📧"],
    // Sign-in username change (issue #1751).
    ["auth.username_changed", "🪪"],
    // Password reset from the command line.
    ["auth.password_reset", "🔓"],
    // OIDC super-admin group sync (spec 2026-11-21-02).
    ["auth.super_admin_changed", "👑"],
    // Org-wide two-factor requirement (spec 2026-12-13-10).
    ["org.two_factor_requirement.enabled", "🛡️"],
    ["org.two_factor_requirement.disabled", "🔕"],
    ["org.access_review.completed", "✅"],
    ["org.audit_log.exported", "📤"],
    ["org.evidence_pack.generated", "🗂️"],
    ["org.audit_retention.changed", "🗄️"],
    ["auth.signing_key_rotated", "🔑"],
    ["auth.signing_key_revoked", "🔑"],
  ];

  it.each(BINDING_PAIRS)("%s pairs with %s", (eventType, emoji) => {
    expect(getEventEmoji(eventType)).toBe(emoji);
    expect(EVENT_TYPE_REGISTRY[eventType]?.emoji).toBe(emoji);
  });

  it("has no registry entries outside the binding list above", () => {
    const bound = new Set(BINDING_PAIRS.map(([eventType]) => eventType));
    expect(Object.keys(EVENT_TYPE_REGISTRY).sort()).toEqual(
      [...bound].sort(),
    );
  });

  it("every registered event type is a real backend constant", () => {
    for (const eventType of Object.keys(EVENT_TYPE_REGISTRY)) {
      expect(BACKEND_EVENT_TYPES).toContain(eventType);
    }
  });

  it("INTENTIONALLY_UNMAPPED and EVENT_TYPE_REGISTRY never overlap", () => {
    for (const eventType of Object.keys(INTENTIONALLY_UNMAPPED)) {
      expect(EVENT_TYPE_REGISTRY[eventType]).toBeUndefined();
    }
  });

  // EventTypeLabel reads EVENT_TYPE_MARKS, not the emoji registry. A type
  // added to one and not the other would get an emoji in the badge but a
  // generic family icon on the events page.
  it("EVENT_TYPE_MARKS covers exactly the registry types", () => {
    expect(Object.keys(EVENT_TYPE_MARKS).sort()).toEqual(
      Object.keys(EVENT_TYPE_REGISTRY).sort(),
    );
  });
});

describe("the audit families read as their own colour blocks", () => {
  // The audit page is scanned by colour before it is read, so a security event
  // and a configuration event must not share a tint. These assert the family
  // fallbacks the registry does NOT cover.
  it.each([
    "member.invited",
    "member.joined",
    "member.removed",
    "member.role_changed",
  ])("%s reads as a membership change", (eventType) => {
    expect(getEventTone(eventType)).toContain("violet");
  });

  it.each([
    "integration.created",
    "escalation_policy.updated",
    "oncall_schedule.deleted",
    "status_page.created",
    "maintenance_window.updated",
    "config.applied",
    "org.settings_updated",
  ])("%s reads as a configuration change", (eventType) => {
    // Configuration is the product blue, the --primary token (spec
    // 2026-09-24-01 moved it off the raw Tailwind blue-500 tint).
    expect(getEventTone(eventType)).toContain("text-primary");
    expect(getEventTone(eventType)).not.toContain("blue-");
  });

  it("a failed login does not read like anything else", () => {
    // Positive control against a fallback that quietly returned "" for the
    // whole auth family: the tone must be a real class list.
    expect(getEventTone("auth.login_failed")).not.toBe("");
    expect(getEventTone("auth.login_failed")).toContain("destructive");
    expect(getEventTone("auth.login_succeeded")).toContain("emerald");
  });
});

// The guard above resolves labels through the ENGLISH bundle only, which is
// what getEventLabel sees in an English session — and nowhere else. A type
// shipped with an English label and three gaps renders its raw code
// ("member.role_changed") to every French, German and Spanish operator, which
// is exactly as broken as having no label at all, and is invisible to a suite
// that only ever loads `en`.
describe("every backend event type has a label in every locale", () => {
  const BUNDLES: [string, { types: Record<string, string> }][] = [
    ["en", eventsEn],
    ["fr", eventsFr],
    ["de", eventsDe],
    ["es", eventsEs],
  ];

  it.each(BUNDLES)("%s covers every event type", (locale, bundle) => {
    const missing = BACKEND_EVENT_TYPES.filter(
      (eventType) => !bundle.types[eventType],
    );

    expect(
      missing,
      `src/locales/${locale}/events.json has no types.<type> entry for ` +
        `${missing.join(", ")} — getEventLabel would render the raw code to ` +
        `every ${locale} operator.`,
    ).toEqual([]);
  });

  it("the bundles really were loaded (positive control)", () => {
    for (const [, bundle] of BUNDLES) {
      expect(Object.keys(bundle.types).length).toBeGreaterThan(15);
    }
  });
});

describe("an unmapped event type still degrades gracefully", () => {
  it("has no emoji and the neutral outline tone", () => {
    expect(getEventEmoji("something.unmapped")).toBeUndefined();
    expect(getEventTone("something.unmapped")).toBe("");
  });
});

// Spec 2026-09-28-02: the payload already carries the agent's identity
// (target_name / region / reason, see models.AgentEventPayload* and
// audit.PayloadKeyTargetName) — these getters read it and nothing else, and
// every one of them returns undefined when the key is missing so the caller
// can skip the line entirely.
describe("agent identity getters read the payload, and nothing else", () => {
  const fullPayload = {
    eventType: "agent.disconnected",
    payload: {
      target_type: "agent",
      target_uid: "ag-74782dfcd3e5",
      target_name: "74782dfcd3e5",
      region: "@acme-paris",
      reason: "ping_timeout",
    },
  };

  it("reads name, region and a known reason off a full payload", () => {
    expect(getEventAgentName(fullPayload)).toBe("74782dfcd3e5");
    expect(getEventAgentRegion(fullPayload)).toBe("@acme-paris");
    expect(getEventDisconnectReason(fullPayload)).toBe("ping_timeout");
  });

  it("leaves a region-only row's name undefined", () => {
    const regionOnly = {
      eventType: "agent.disconnected",
      payload: { region: "@acme-paris", reason: "revoked" },
    };
    expect(getEventAgentName(regionOnly)).toBeUndefined();
    expect(getEventAgentRegion(regionOnly)).toBe("@acme-paris");
    expect(getEventDisconnectReason(regionOnly)).toBe("revoked");
  });

  it("reads the connection ID that pairs a connect with its disconnect", () => {
    expect(
      getEventAgentConnectionId({
        payload: { ...fullPayload.payload, connection_id: "3f9a0c1e" },
      }),
    ).toBe("3f9a0c1e");
    expect(getEventAgentConnectionId(fullPayload)).toBeUndefined();
  });

  it("drops an unknown reason rather than returning a raw machine code", () => {
    expect(
      getEventDisconnectReason({
        eventType: "agent.disconnected",
        payload: { reason: "exploded" },
      }),
    ).toBeUndefined();
  });

  it("is all undefined on a non-agent event", () => {
    const notAgent = {
      eventType: "incident.created",
      payload: { check_name: "Payments API", check_slug: "payments-api" },
    };
    expect(getEventAgentName(notAgent)).toBeUndefined();
    expect(getEventAgentRegion(notAgent)).toBeUndefined();
    expect(getEventDisconnectReason(notAgent)).toBeUndefined();
  });

  it("exposes the registered mark as the chip icon", () => {
    // event-log-table.tsx renders this at chip size instead of importing
    // Plug/Unplug itself (spec 2026-09-28-02 proposal step 2).
    expect(getEventLucideIcon("agent.connected")).toBe(Plug);
    expect(getEventLucideIcon("agent.disconnected")).toBe(Unplug);
    expect(getEventLucideIcon("integration.audit_stream.failing")).toBe(Unplug);
    expect(getEventLucideIcon("integration.audit_stream.recovered")).toBe(Plug);
  });
});

describe("getEventRegionName names the region of a region.* event", () => {
  it("prefers the human name over the slug", () => {
    expect(
      getEventRegionName({
        eventType: "region.offline",
        payload: { region: "eu-fsn", regionName: "Europe (Falkenstein)" },
      }),
    ).toBe("Europe (Falkenstein)");
  });

  it("falls back to the slug, and is undefined on other events", () => {
    expect(
      getEventRegionName({ eventType: "region.recovered", payload: { region: "eu-fsn" } }),
    ).toBe("eu-fsn");
    expect(getEventRegionName({ eventType: "region.offline", payload: {} })).toBeUndefined();
    expect(
      getEventRegionName({ eventType: "agent.connected", payload: { region: "@acme-paris" } }),
    ).toBeUndefined();
  });
});

// solidping-business#28, #30, #31: the Events page named neither the
// integration an integration.* row was about nor what a statuspage.incident.*
// row published or resolved, although the payload carries both.
describe("getEventIntegration", () => {
  it("names the integration and keeps its uid for a link", () => {
    expect(
      getEventIntegration({
        eventType: "integration.updated",
        payload: { target_type: "integration", target_uid: "int-1", target_name: "Ops Slack" },
      }),
    ).toEqual({ name: "Ops Slack", uid: "int-1" });
  });

  it("drops the uid of a deleted integration: there is nothing to open", () => {
    expect(
      getEventIntegration({
        eventType: "integration.deleted",
        payload: { target_uid: "int-1", target_name: "Ops Slack" },
      }),
    ).toEqual({ name: "Ops Slack", uid: undefined });
  });

  it("ignores other event types and rows without a name", () => {
    expect(
      getEventIntegration({ eventType: "member.invited", payload: { target_name: "bob" } }),
    ).toBeUndefined();
    expect(getEventIntegration({ eventType: "integration.created", payload: {} })).toBeUndefined();
  });
});

describe("getEventPublication", () => {
  it("returns the public title and the incident from the payload", () => {
    expect(
      getEventPublication({
        eventType: "statuspage.incident.resolved",
        payload: { public_title: "API is degraded", incident_uid: "inc-1" },
      }),
    ).toEqual({ title: "API is degraded", incidentUid: "inc-1" });
  });

  it("prefers the event's own incidentUid when set", () => {
    expect(
      getEventPublication({
        eventType: "statuspage.incident.published",
        incidentUid: "inc-2",
        payload: { public_title: "API is degraded", incident_uid: "inc-1" },
      }),
    ).toEqual({ title: "API is degraded", incidentUid: "inc-2" });
  });

  it("ignores other event types and rows without a title", () => {
    expect(
      getEventPublication({ eventType: "incident.resolved", payload: { public_title: "x" } }),
    ).toBeUndefined();
    expect(
      getEventPublication({ eventType: "statuspage.incident.published", payload: {} }),
    ).toBeUndefined();
  });
});

describe("getEscalatedDetail", () => {
  it("reads step, policy and targets", () => {
    const d = getEscalatedDetail({
      eventType: "incident.escalated",
      payload: {
        step_position: 2,
        policy_name: "Night Ops",
        targets: [
          { type: "integration", uid: "i1", name: "Ops Slack" },
          { type: "user", uid: "u1", name: "alice" },
          { type: "all_admins" },
        ],
      },
    });
    expect(d?.stepPosition).toBe(2);
    expect(d?.policyName).toBe("Night Ops");
    expect(d?.targets.map((t) => t.name)).toEqual(["Ops Slack", "alice", undefined]);
    expect(d?.targets[0].uid).toBe("i1");
  });

  it("handles an old row without targets", () => {
    const d = getEscalatedDetail({
      eventType: "incident.escalated",
      payload: { step_position: 1, target_count: 3 },
    });
    expect(d?.targets).toEqual([]);
    expect(d?.policyName).toBeUndefined();
  });

  it("ignores other event types", () => {
    expect(getEscalatedDetail({ eventType: "check.created", payload: {} })).toBeUndefined();
  });
});

describe("getEventFailedLogin", () => {
  it("reads the tried account, the count and the member name", () => {
    expect(
      getEventFailedLogin({
        eventType: "auth.login_failed",
        payload: { email: "Bob@acme.com", target_name: "Bob@acme.com", count: 3 },
        targetUserName: "Bob",
      }),
    ).toEqual({ email: "Bob@acme.com", count: 3, memberName: "Bob" });
  });

  it("defaults the count to one and has no name for an unknown account", () => {
    expect(
      getEventFailedLogin({ eventType: "auth.login_failed", payload: { target_name: "x@acme.com" } }),
    ).toEqual({ email: "x@acme.com", count: 1, memberName: undefined });
  });

  it("ignores other event types and rows without an account", () => {
    expect(getEventFailedLogin({ eventType: "auth.login_succeeded", payload: { email: "a@acme.com" } })).toBeUndefined();
    expect(getEventFailedLogin({ eventType: "auth.login_failed", payload: {} })).toBeUndefined();
  });
});

// A paused sample (spec 2026-12-16-22): its own label, a neutral mark, and the
// error it failed with as the detail line.
describe("check.sample_unavailable", () => {
  it("is never drawn in the failure tone", () => {
    expect(EVENT_TYPE_MARKS["check.sample_unavailable"]?.tone).toBe("text-muted-foreground");
    expect(EVENT_TYPE_REGISTRY["check.sample_unavailable"]?.tone).not.toContain("destructive");
  });

  it("reads the error of the payload", () => {
    expect(
      getEventSampleError({ eventType: "check.sample_unavailable", payload: { error: "ping: permission denied" } }),
    ).toBe("ping: permission denied");
  });

  it("has no detail without an error, nor for another event", () => {
    expect(getEventSampleError({ eventType: "check.sample_unavailable", payload: {} })).toBeUndefined();
    expect(getEventSampleError({ eventType: "check.sample_unavailable" })).toBeUndefined();
    expect(getEventSampleError({ eventType: "check.created", payload: { error: "x" } })).toBeUndefined();
  });
});
