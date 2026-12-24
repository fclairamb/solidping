import type { TranslateFn } from "@/lib/i18n-types";
import type { ReactNode } from "react";
import {
  AlarmClockOff,
  AtSign,
  Crown,
  BellOff,
  Calendar,
  CircleAlert,
  CircleCheck,
  CircleX,
  Cpu,
  Eye,
  Globe,
  IdCard,
  KeyRound,
  LogIn,
  LogOut,
  type LucideIcon,
  Megaphone,
  MessageSquare,
  Pencil,
  Plug,
  Clock,
  Rocket,
  RotateCcw,
  Settings,
  ShieldAlert,
  ShieldCheck,
  ShieldOff,
  ShieldX,
  Shuffle,
  Sparkles,
  Pin,
  CirclePause,
  Eraser,
  TrendingUp,
  Undo2,
  Unplug,
  Radar,
  UserCheck,
  Users,
  Wifi,
  WifiOff,
  Wrench,
} from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

// Tone classes shared between the per-type registry below and the family
// fallback in getEventTone, so a type that graduates from "family default"
// to "explicit override" (or back) never has to invent a new string.
const TONE_DESTRUCTIVE = "border-destructive/20 bg-destructive/10 text-destructive";
const TONE_EMERALD =
  "border-emerald-500/20 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400";
const TONE_AMBER = "border-amber-500/20 bg-amber-500/10 text-amber-700 dark:text-amber-400";
// Configuration / informational events: the product blue (--primary).
const TONE_PRIMARY = "border-primary/20 bg-primary/10 text-primary-strong";
const TONE_VIOLET = "border-violet-500/20 bg-violet-500/10 text-violet-700 dark:text-violet-400";
const TONE_SLATE = "border-slate-500/20 bg-slate-500/10 text-slate-700 dark:text-slate-400";

// EVENT_TYPE_REGISTRY is the canonical, per-event-type visual identity: one
// emoji and one tone per event type, used everywhere an event is rendered
// (event lists, the dashboard feed, notification lists, the incident
// timeline). It intentionally covers only the event types that need a
// specific pairing — everything else falls back to the coarser per-family
// rules below it (getEventIcon / getEventTone), so an event type shipped
// without a registry entry still renders something reasonable rather than
// nothing.
//
// These pairs are binding product-wide: the backend chat integrations that
// hand-author their own messages (msteamsbot.go, Telegram, Slack) are kept
// aligned to the SAME emoji for the SAME event type — see
// server/internal/notifications/msteamsbot.go and
// server/internal/integrations/telegram/message.go. Do not pick a
// different emoji for one of these types without also updating those
// surfaces.
export const EVENT_TYPE_REGISTRY: Record<string, { emoji: string; tone: string }> = {
  "incident.created": { emoji: "🔴", tone: TONE_DESTRUCTIVE },
  "incident.reopened": { emoji: "🔁", tone: TONE_DESTRUCTIVE },
  "incident.escalated": { emoji: "⚠️", tone: TONE_DESTRUCTIVE },
  "incident.escalation_failed": { emoji: "❌", tone: TONE_DESTRUCTIVE },
  "incident.resolved": { emoji: "🟢", tone: TONE_EMERALD },
  "incident.acknowledged": { emoji: "✅", tone: TONE_AMBER },
  "incident.unacknowledged": { emoji: "↩️", tone: TONE_AMBER },
  "incident.snoozed": { emoji: "💤", tone: TONE_SLATE },
  "incident.comment": { emoji: "💬", tone: TONE_PRIMARY },
  "incident.postmortem_updated": { emoji: "🗒️", tone: TONE_SLATE },
  "incident.targets_changed": { emoji: "🎯", tone: TONE_SLATE },
  // Status-page publication lifecycle (spec 2026-08-19-08). These are
  // CUSTOMER-VISIBLE facts and are deliberately distinct from the internal
  // incident.* pair above: an operational incident opening and a public
  // incident being published are different events, at different times, and
  // most incidents never produce the second at all. The 📣 / 📝 / ✅-adjacent
  // emoji set says "announcement", not "outage", so a mixed feed reads
  // correctly at a glance; the tones follow the same severity language as the
  // internal events (opened = destructive, edited = blue, closed = emerald).
  "statuspage.incident.published": { emoji: "📣", tone: TONE_DESTRUCTIVE },
  "statuspage.incident.updated": { emoji: "📝", tone: TONE_PRIMARY },
  "statuspage.incident.resolved": { emoji: "📗", tone: TONE_EMERALD },
  // A webhook/Slack subscription that tripped the delivery circuit breaker
  // (spec 2026-08-21-07). Destructive rather than amber on purpose: the only
  // other symptom is notifications silently stopping, which nobody notices
  // until the next incident — so this must read as broken, not as noise. 🔇
  // says "this channel went quiet" rather than reusing an outage emoji, since
  // the monitored service is fine and the delivery path is not.
  "statuspage.subscriber.disabled": { emoji: "🔇", tone: TONE_DESTRUCTIVE },
  // A custom domain that stayed unreachable past its grace window and stopped
  // serving the status page (spec 2026-08-23-03). Destructive for the same
  // reason as the row above it: the page is DARK on the hostname a customer
  // publishes to their own customers, and the only other symptom is discovering
  // it during an outage. 🌐 mirrors the Globe icon the custom-domain card uses,
  // so the row is recognisable as "your domain" rather than as another
  // publication event — the tone, not the emoji, carries the severity.
  "statuspage.custom_domain.demoted": { emoji: "🌐", tone: TONE_DESTRUCTIVE },
  // A SolidPing region went dark and some of this org's checks are not running
  // anywhere, then came back (spec 2026-09-25-03). Destructive / emerald like
  // an incident opening and resolving, but with a signal emoji rather than an
  // outage dot: it is OUR outage, not the org's target going down.
  "region.offline": { emoji: "📴", tone: TONE_DESTRUCTIVE },
  "region.recovered": { emoji: "📶", tone: TONE_EMERALD },
  // An audit stream down for an hour, and back (spec 2026-12-16-04): the
  // org's SIEM is blind, so the row reads as a failure, not a config change.
  "integration.audit_stream.failing": { emoji: "📭", tone: TONE_DESTRUCTIVE },
  "integration.audit_stream.recovered": { emoji: "📬", tone: TONE_EMERALD },
  // An automatically placed check moved off a region that went dark (spec
  // 2026-09-25-06). Emerald: the platform routed around its own outage and the
  // check kept running — nothing for the org to fix. 🔀 reads as "rerouted".
  "check.placement_changed": { emoji: "🔀", tone: TONE_EMERALD },
  // A dns check stored its first change-detection baseline for a region (spec
  // 2026-10-03-04). Bookkeeping, nothing to fix: emerald, 📌 for "pinned".
  "check.baseline_captured": { emoji: "📌", tone: TONE_EMERALD },
  // A first-boot sample that never worked from this server was paused instead
  // of opening an incident (spec 2026-12-16-21). Slate, never the failure
  // tone: the target is fine, the sample just cannot run here.
  "check.sample_unavailable": { emoji: "⏸️", tone: TONE_SLATE },
  // An admin deleted the history of a check before a date (issue #1211).
  // Amber: deliberate, but data went. 🧹 for "swept".
  "check.history_reset": { emoji: "🧹", tone: TONE_AMBER },
  // Who can read a check template changed (spec 2026-12-17-32): a sharing
  // decision, not a failure. Slate, 🔗 for "shared by link".
  "check.template_visibility_changed": { emoji: "🔗", tone: TONE_SLATE },
  // AI-authored js checks (spec 2026-10-03-07). An attempt and the token
  // usage are bookkeeping (slate); a proposal waits on a human (amber); an
  // applied repair changed the check by itself (violet, it is not an outage).
  "check.ai_repair_attempted": { emoji: "🤖", tone: TONE_SLATE },
  "check.ai_repair_proposed": { emoji: "📝", tone: TONE_AMBER },
  "check.ai_repair_applied": { emoji: "🛠️", tone: TONE_VIOLET },
  // A repaired script reached a host outside its grant: back to a human.
  "check.ai_repair_revoked": { emoji: "🚫", tone: TONE_AMBER },
  "check.ai_usage": { emoji: "🧮", tone: TONE_SLATE },
  // One of the org's private-location agents connected or lost its connection
  // (spec 2026-09-25-05). The disconnect is amber, not destructive: a single
  // agent dropping is routine (restart, upgrade) and the location's liveness
  // monitor is what pages when it matters. 🔌 / 🪫 read as "plugged in" /
  // "ran out", distinct from the region pair above, which is SolidPing's own.
  "agent.connected": { emoji: "🔌", tone: TONE_EMERALD },
  "agent.disconnected": { emoji: "🪫", tone: TONE_AMBER },
  "agent.outdated": { emoji: "⏳", tone: TONE_AMBER },
  "agent.sealing_key_rotated": { emoji: "🗝️", tone: TONE_SLATE },
  // Post-quantum sealing keys (issue #1177 part C).
  "agent.out_of_sync": { emoji: "⏳", tone: TONE_AMBER },
  "private_region.sealing_switched": { emoji: "🗝️", tone: TONE_SLATE },
  // Discovery scans run from a private location (spec 2026-10-22-04). A refused
  // chunk is amber: the agent's allow-list said no, nothing is broken.
  "discovery.scan_started": { emoji: "📡", tone: TONE_SLATE },
  "discovery.scan_canceled": { emoji: "🛑", tone: TONE_SLATE },
  "discovery.chunk_refused": { emoji: "🚧", tone: TONE_AMBER },
  // Security audit trail (spec 2026-08-21-09). Only the auth family gets an
  // explicit identity: these are the rows an operator scans a security review
  // for, and they must be told apart at a glance from the configuration
  // changes around them. The rest of the new families (member.*,
  // integration.*, escalation_policy.*, oncall_schedule.*, status_page.*,
  // maintenance_window.*, config.applied, org.settings_updated) deliberately
  // ride the family fallbacks below — see INTENTIONALLY_UNMAPPED in
  // event-display.test.ts.
  //
  // Like the statuspage.* set, dash0 is the sole owner of this pairing: no
  // backend chat integration hand-authors a message for an auth event.
  "auth.login_succeeded": { emoji: "🔓", tone: TONE_EMERALD },
  "auth.login_failed": { emoji: "⛔", tone: TONE_DESTRUCTIVE },
  "auth.logout": { emoji: "🚪", tone: TONE_SLATE },
  "auth.token_created": { emoji: "🔑", tone: TONE_PRIMARY },
  "auth.token_revoked": { emoji: "🔒", tone: TONE_AMBER },
  // A credential presented by a party it was not issued to (spec
  // 2026-08-21-09). Destructive, not amber: this is not routine credential
  // housekeeping like the two above it — it is a leaked token being tried, or
  // a confused-deputy bug, and it must not read as bookkeeping in a feed.
  "auth.token_misuse": { emoji: "🚨", tone: TONE_DESTRUCTIVE },
  // A super admin viewing the dashboard as one of this org's users (spec
  // 2026-09-29-03). Amber: not an attack, but not routine either — an org
  // admin reading the log should notice it.
  "auth.impersonation_started": { emoji: "🎭", tone: TONE_AMBER },
  // A member's sign-in email changed, by themselves or by a super admin
  // (spec 2026-09-30-08). Amber: an account-takeover path worth noticing.
  "auth.email_changed": { emoji: "📧", tone: TONE_AMBER },
  // A member set, changed or removed their sign-in username (issue #1751).
  // Amber like the email: another way into the account.
  "auth.username_changed": { emoji: "🪪", tone: TONE_AMBER },
  // An operator reset the password from the server's command line.
  "auth.password_reset": { emoji: "🔓", tone: TONE_AMBER },
  // The OIDC super-admin group claim granted or revoked instance super admin
  // (spec 2026-11-21-02). Amber: a privilege change worth noticing.
  "auth.super_admin_changed": { emoji: "👑", tone: TONE_AMBER },
  "auth.signing_key_rotated": { emoji: "🔑", tone: TONE_EMERALD },
  "auth.signing_key_revoked": { emoji: "🔑", tone: TONE_AMBER },
  // The org-wide two-factor requirement turned on or off (spec
  // 2026-12-13-10). On is a hardening (emerald); off weakens the org (amber).
  "org.two_factor_requirement.enabled": { emoji: "🛡️", tone: TONE_EMERALD },
  "org.two_factor_requirement.disabled": { emoji: "🔕", tone: TONE_AMBER },
  // An admin marked the periodic access review done (spec 2026-12-13-11).
  "org.access_review.completed": { emoji: "✅", tone: TONE_EMERALD },
  // A member exported the audit log (spec 2026-12-13-12).
  "org.audit_log.exported": { emoji: "📤", tone: TONE_SLATE },
  // An admin downloaded the evidence pack of a period (spec 2026-12-13-12).
  "org.evidence_pack.generated": { emoji: "🗂️", tone: TONE_SLATE },
  // An owner changed the audit log retention (spec 2026-12-16-32).
  "org.audit_retention.changed": { emoji: "🗄️", tone: TONE_SLATE },
};

// CONFIG_EVENT_FAMILIES are the audit families that describe a configuration
// change. They share one tone (blue, the established "configuration" colour of
// check.* and status_update.*) and one icon, because in an audit table the
// distinction that matters at a glance is security-vs-configuration, not which
// of eight resources was edited — the event label already says that.
const CONFIG_EVENT_FAMILIES = [
  "integration.",
  "escalation_policy.",
  "oncall_schedule.",
  "status_page.",
  "maintenance_window.",
  "team.",
  "knowledge.",
  "config.",
  "org.settings_updated",
] as const;

function isConfigEvent(eventType: string): boolean {
  return CONFIG_EVENT_FAMILIES.some((family) => eventType.startsWith(family));
}

// getEventEmoji returns the registry emoji for an event type, or undefined
// for a type with no specific pairing (the family fallback rules have no
// emoji of their own — only a tone and a lucide icon).
export function getEventEmoji(eventType?: string): string | undefined {
  if (!eventType) return undefined;
  return EVENT_TYPE_REGISTRY[eventType]?.emoji;
}

// The two *circle* emojis in the registry are drawn as CSS dots instead of
// being set as glyphs. Apple Color Emoji renders 🟢 as a glossy sphere — a
// white highlight, a gradient body and a dark rim — while 🔴 is a flat disc,
// so a feed mixing "incident opened" and "incident resolved" rows showed two
// dots that did not look like they belonged to the same set. A dot we draw
// ourselves is flat in both colors, tracks the theme, and stays crisp at any
// zoom. The registry entries themselves are untouched: the emoji are still the
// binding identity shared with the Slack/Teams/Telegram messages.
const EMOJI_DOT_TONE: Record<string, string> = {
  "🔴": "bg-destructive",
  "🟢": "bg-emerald-500",
};

// Every event mark — dot, emoji or lucide icon — is boxed to the same 16px
// square, so the label column starts at the same x on every row. Emoji glyphs
// are wider than 16px at `text-base`, which is what made the old feed's left
// edge ragged.
function EventMarkBox({ children }: { children: ReactNode }) {
  return (
    <span
      className="inline-flex size-4 shrink-0 items-center justify-center leading-none"
      aria-hidden="true"
    >
      {children}
    </span>
  );
}

export function getEventIcon(eventType?: string) {
  if (!eventType) return <Calendar className="h-4 w-4" />;

  const emoji = getEventEmoji(eventType);
  if (emoji) {
    const dotTone = EMOJI_DOT_TONE[emoji];
    return (
      <EventMarkBox>
        {dotTone ? (
          <span className={cn("size-2.5 rounded-full", dotTone)} />
        ) : (
          <span className="text-[13px]">{emoji}</span>
        )}
      </EventMarkBox>
    );
  }

  if (eventType.startsWith("check.")) {
    return <Cpu className="h-4 w-4 text-primary" />;
  }
  if (eventType === "incident.resolved") {
    return <Calendar className="h-4 w-4 text-green-500" />;
  }
  if (eventType.startsWith("incident.")) {
    return <Calendar className="h-4 w-4 text-yellow-500" />;
  }
  if (eventType.startsWith("org.activation.")) {
    return <Rocket className="h-4 w-4 text-purple-500" />;
  }
  if (eventType.startsWith("member.")) {
    return <Users className="h-4 w-4 text-violet-500" />;
  }
  if (isConfigEvent(eventType)) {
    return <Settings className="h-4 w-4 text-primary" />;
  }
  return <Calendar className="h-4 w-4" />;
}

// getEventTone maps an event type to the badge classes for its family, so an
// audit log can be scanned by color before it is read. The tint is decoration
// layered on the translated label — never the only signal — and an
// unrecognized type falls back to the neutral outline badge rather than
// inventing a color. A per-type registry entry (see EVENT_TYPE_REGISTRY)
// wins over the family default when both apply.
//
// Families: failure/escalation reads red, recovery reads emerald, operator
// acknowledgement reads amber, configuration changes read blue, and
// onboarding milestones read violet.
export function getEventTone(eventType?: string): string {
  if (!eventType) return "";

  const registered = EVENT_TYPE_REGISTRY[eventType];
  if (registered) return registered.tone;

  if (
    eventType === "incident.created" ||
    eventType === "incident.opened" ||
    eventType === "incident.reopened" ||
    eventType === "incident.escalated" ||
    eventType === "incident.escalation_failed"
  ) {
    return TONE_DESTRUCTIVE;
  }
  if (eventType === "incident.resolved") {
    return TONE_EMERALD;
  }
  if (eventType.startsWith("incident.")) {
    return TONE_AMBER;
  }
  if (eventType.startsWith("check.") || eventType.startsWith("status_update.")) {
    return TONE_PRIMARY;
  }
  if (eventType.startsWith("org.activation.")) {
    return TONE_VIOLET;
  }
  // Membership changes are people-shaped, not configuration-shaped: who is in
  // the org is the question an access review asks, so they get their own tone
  // rather than melting into the blue configuration block.
  if (eventType.startsWith("member.")) {
    return TONE_VIOLET;
  }
  if (isConfigEvent(eventType)) {
    return TONE_PRIMARY;
  }
  return "";
}

// EventTypeBadge is the one canonical rendering of "which event was this" —
// emoji (when the registry has one) + translated label + tone — used
// wherever an event type needs to be shown to an operator: notification
// lists, the notification detail page, the events page, the dashboard feed,
// and the incident timeline. The emoji and tint are decoration layered on
// the label; the label alone is never dropped, so the badge never relies on
// color or emoji as the only signal.
export function EventTypeBadge({
  eventType,
  t,
  className,
}: {
  eventType?: string;
  t: TranslateFn;
  className?: string;
}) {
  const emoji = getEventEmoji(eventType);
  const dotTone = emoji ? EMOJI_DOT_TONE[emoji] : undefined;

  return (
    <Badge
      variant="outline"
      className={cn("gap-1.5 text-xs font-medium", getEventTone(eventType), className)}
      title={eventType}
      data-testid="event-type-badge"
    >
      {/* Same substitution as getEventIcon: the circle emojis become drawn
          dots so they read as one set with the badge's own tint. */}
      {emoji &&
        (dotTone ? (
          <span
            className={cn("size-2 shrink-0 rounded-full", dotTone)}
            aria-hidden="true"
          />
        ) : (
          <span aria-hidden="true">{emoji}</span>
        ))}
      <span>{getEventLabel(eventType, t)}</span>
    </Badge>
  );
}

// Icon colors for EventTypeLabel. Unlike the badge tones above, most events
// get NO color here: a routine sign-in or config change is muted, so the few
// rows that are colored (incidents, security failures) stand out in a log.
const MARK_DANGER = "text-destructive";
const MARK_SUCCESS = "text-emerald-600 dark:text-emerald-400";
const MARK_WARNING = "text-amber-600 dark:text-amber-400";
const MARK_QUIET = "text-muted-foreground";

type EventMark = {
  icon: LucideIcon;
  tone: string;
  // loud events get a bold label and, in log tables, a red row stripe.
  loud?: boolean;
};

// EVENT_TYPE_MARKS is the dash0-only icon identity used by EventTypeLabel.
// It sits beside EVENT_TYPE_REGISTRY rather than replacing its emoji, which
// stay the binding identity shared with the Slack/Teams/Telegram messages.
export const EVENT_TYPE_MARKS: Record<string, EventMark> = {
  "incident.created": { icon: CircleAlert, tone: MARK_DANGER },
  "incident.reopened": { icon: RotateCcw, tone: MARK_DANGER },
  "incident.escalated": { icon: TrendingUp, tone: MARK_DANGER, loud: true },
  "incident.escalation_failed": { icon: CircleX, tone: MARK_DANGER, loud: true },
  "incident.resolved": { icon: CircleCheck, tone: MARK_SUCCESS },
  "incident.acknowledged": { icon: UserCheck, tone: MARK_WARNING },
  "incident.unacknowledged": { icon: Undo2, tone: MARK_WARNING },
  "incident.snoozed": { icon: AlarmClockOff, tone: MARK_QUIET },
  "incident.comment": { icon: MessageSquare, tone: MARK_QUIET },
  "incident.postmortem_updated": { icon: Pencil, tone: MARK_QUIET },
  "incident.targets_changed": { icon: Pencil, tone: MARK_QUIET },
  "statuspage.incident.published": { icon: Megaphone, tone: MARK_DANGER },
  "statuspage.incident.updated": { icon: Pencil, tone: MARK_QUIET },
  "statuspage.incident.resolved": { icon: CircleCheck, tone: MARK_SUCCESS },
  "statuspage.subscriber.disabled": { icon: BellOff, tone: MARK_DANGER },
  "statuspage.custom_domain.demoted": { icon: Globe, tone: MARK_DANGER },
  "region.offline": { icon: WifiOff, tone: MARK_DANGER, loud: true },
  "region.recovered": { icon: Wifi, tone: MARK_SUCCESS },
  "integration.audit_stream.failing": { icon: Unplug, tone: MARK_DANGER },
  "integration.audit_stream.recovered": { icon: Plug, tone: MARK_SUCCESS },
  "check.placement_changed": { icon: Shuffle, tone: MARK_SUCCESS },
  "check.baseline_captured": { icon: Pin, tone: MARK_QUIET },
  "check.sample_unavailable": { icon: CirclePause, tone: MARK_QUIET },
  "check.history_reset": { icon: Eraser, tone: MARK_WARNING },
  "check.template_visibility_changed": { icon: Globe, tone: MARK_QUIET },
  "check.ai_repair_attempted": { icon: Sparkles, tone: MARK_QUIET },
  "check.ai_repair_proposed": { icon: Sparkles, tone: MARK_WARNING },
  "check.ai_repair_applied": { icon: Wrench, tone: MARK_SUCCESS },
  "check.ai_repair_revoked": { icon: ShieldAlert, tone: MARK_WARNING },
  "check.ai_usage": { icon: Cpu, tone: MARK_QUIET },
  "agent.connected": { icon: Plug, tone: MARK_SUCCESS },
  "agent.disconnected": { icon: Unplug, tone: MARK_WARNING },
  "agent.outdated": { icon: Clock, tone: MARK_WARNING },
  "agent.sealing_key_rotated": { icon: KeyRound, tone: MARK_QUIET },
  "agent.out_of_sync": { icon: Clock, tone: MARK_WARNING },
  "private_region.sealing_switched": { icon: KeyRound, tone: MARK_QUIET },
  "discovery.scan_started": { icon: Radar, tone: MARK_QUIET },
  "discovery.scan_canceled": { icon: Radar, tone: MARK_QUIET },
  "discovery.chunk_refused": { icon: ShieldX, tone: MARK_WARNING },
  "auth.login_succeeded": { icon: LogIn, tone: MARK_QUIET },
  "auth.login_failed": { icon: ShieldX, tone: MARK_DANGER },
  "auth.logout": { icon: LogOut, tone: MARK_QUIET },
  "auth.token_created": { icon: KeyRound, tone: MARK_QUIET },
  "auth.token_revoked": { icon: KeyRound, tone: MARK_QUIET },
  "auth.token_misuse": { icon: ShieldAlert, tone: MARK_DANGER, loud: true },
  "auth.impersonation_started": { icon: Eye, tone: MARK_WARNING },
  "auth.signing_key_rotated": { icon: KeyRound, tone: MARK_WARNING },
  "auth.signing_key_revoked": { icon: KeyRound, tone: MARK_WARNING },
  "auth.email_changed": { icon: AtSign, tone: MARK_WARNING },
  "auth.username_changed": { icon: IdCard, tone: MARK_WARNING },
  "auth.password_reset": { icon: KeyRound, tone: MARK_WARNING },
  "auth.super_admin_changed": { icon: Crown, tone: MARK_WARNING },
  "org.two_factor_requirement.enabled": { icon: ShieldCheck, tone: MARK_QUIET },
  "org.two_factor_requirement.disabled": { icon: ShieldOff, tone: MARK_WARNING },
  "org.access_review.completed": { icon: ShieldCheck, tone: MARK_QUIET },
  "org.audit_log.exported": { icon: ShieldCheck, tone: MARK_QUIET },
  "org.evidence_pack.generated": { icon: ShieldCheck, tone: MARK_QUIET },
  "org.audit_retention.changed": { icon: ShieldCheck, tone: MARK_QUIET },
};

export function getEventMark(eventType?: string): EventMark {
  if (!eventType) return { icon: Calendar, tone: MARK_QUIET };

  const registered = EVENT_TYPE_MARKS[eventType];
  if (registered) return registered;

  if (eventType.startsWith("incident.")) {
    return { icon: CircleAlert, tone: MARK_WARNING };
  }
  if (eventType.startsWith("check.")) return { icon: Cpu, tone: MARK_QUIET };
  if (eventType.startsWith("org.activation.")) {
    return { icon: Rocket, tone: MARK_QUIET };
  }
  if (eventType.startsWith("member.")) return { icon: Users, tone: MARK_QUIET };
  if (isConfigEvent(eventType)) return { icon: Settings, tone: MARK_QUIET };
  return { icon: Calendar, tone: MARK_QUIET };
}

// getEventLucideIcon returns the lucide icon registered for an event type
// (EVENT_TYPE_MARKS), so a sibling table can render the same mark at its own
// size and color without importing lucide itself. Falls back exactly like
// getEventMark.
export function getEventLucideIcon(eventType?: string): LucideIcon {
  return getEventMark(eventType).icon;
}

export function isLoudEvent(eventType?: string): boolean {
  return getEventMark(eventType).loud === true;
}

// getEventRowStripe returns the class for a 3px stripe on the leading edge of
// a log row, or "" for none. Red for loud events (they need action), green
// for events whose icon is green (a recovery), so both ends of an incident
// can be found by scanning the edge of the table. Put it on the row's FIRST
// cell: an inset shadow on a <tr> is not painted by every browser.
export function getEventRowStripe(eventType?: string): string {
  const { tone, loud } = getEventMark(eventType);
  if (loud) return "shadow-[inset_3px_0_0_var(--color-destructive)]";
  if (tone === MARK_SUCCESS) {
    return "shadow-[inset_3px_0_0_var(--color-emerald-500)]";
  }
  return "";
}

// EventTypeLabel is the low-key sibling of EventTypeBadge, for dense logs
// (the events page): an icon and plain text, no pill. Only incident and
// security events carry color, so a column of routine rows stays quiet and
// the rows that matter are the ones that stand out. The label is always
// rendered, so color is never the only signal.
export function EventTypeLabel({
  eventType,
  t,
  className,
}: {
  eventType?: string;
  t: TranslateFn;
  className?: string;
}) {
  const { icon: Icon, tone, loud } = getEventMark(eventType);
  const quiet = tone === MARK_QUIET;

  return (
    <span
      className={cn(
        "inline-flex items-center gap-2 whitespace-nowrap text-sm",
        className,
      )}
      title={eventType}
      data-testid="event-type-label"
    >
      <Icon className={cn("size-4 shrink-0", tone)} aria-hidden="true" />
      <span
        className={cn(
          quiet ? "text-muted-foreground" : "text-foreground",
          loud && "font-semibold",
        )}
      >
        {getEventLabel(eventType, t)}
      </span>
    </span>
  );
}

export function getEventLabel(
  eventType: string | undefined,
  t: TranslateFn,
): string {
  if (!eventType) return t("unknown");
  return t(`types.${eventType}`, { defaultValue: eventType });
}

// getEventDescription returns a human-readable description for an event type,
// or "" when the type has no description. Callers should skip rendering the
// description line when this returns an empty string.
export function getEventDescription(
  eventType: string | undefined,
  t: TranslateFn,
): string {
  if (!eventType) return "";
  return t(`descriptions.${eventType}`, { defaultValue: "" });
}

// getEventCheckName returns the check's name captured in the event payload when
// the event was recorded, falling back to the check's slug for older events
// that only captured check_slug (no check_name). Returns undefined only when
// the payload has neither — fully historical events with no check
// identification at all, or events unrelated to a check.
export function getEventCheckName(event: {
  payload?: Record<string, unknown>;
}): string | undefined {
  const name = event.payload?.check_name;
  if (typeof name === "string" && name.length > 0) return name;

  const slug = event.payload?.check_slug;
  return typeof slug === "string" && slug.length > 0 ? slug : undefined;
}

// getEventAgentName returns the private-location agent's name captured in the
// event payload when the event was recorded (audit.PayloadKeyTargetName =
// "target_name"). Returns undefined when the payload has none, so callers can
// skip the line entirely (historical rows, other event types).
export function getEventAgentName(event: {
  payload?: Record<string, unknown>;
}): string | undefined {
  const name = event.payload?.target_name;
  return typeof name === "string" && name.length > 0 ? name : undefined;
}

// getEventAgentRegion returns the agent's private region (`@<slug>`,
// models.AgentEventPayloadRegion = "region"), or undefined when the payload
// has none.
export function getEventAgentRegion(event: {
  payload?: Record<string, unknown>;
}): string | undefined {
  const region = event.payload?.region;
  return typeof region === "string" && region.length > 0 ? region : undefined;
}

// getEventAgentConnectionId returns the ID of the agent connection an
// agent.connected / agent.disconnected event is about
// (models.AgentEventPayloadConnectionID = "connection_id"): both events of one
// connection carry the same value. Undefined for rows recorded before the
// backend wrote it.
export function getEventAgentConnectionId(event: {
  payload?: Record<string, unknown>;
}): string | undefined {
  const id = event.payload?.connection_id;
  return typeof id === "string" && id.length > 0 ? id : undefined;
}

// getEventRegionName returns the SolidPing region a region.offline /
// region.recovered event is about: the human name (`regionName`) the sweep
// recorded, falling back to the region slug (`region`) for rows without it.
// Returns undefined for every other event type.
export function getEventRegionName(event: {
  eventType?: string;
  payload?: Record<string, unknown>;
}): string | undefined {
  if (event.eventType !== "region.offline" && event.eventType !== "region.recovered") {
    return undefined;
  }
  for (const key of ["regionName", "region"]) {
    const value = event.payload?.[key];
    if (typeof value === "string" && value.length > 0) return value;
  }
  return undefined;
}

// AGENT_DISCONNECT_REASONS mirrors models.AgentDisconnectReason*
// (server/internal/db/models/event.go) — the only reason values the backend
// writes. Kept in sync with that list.
export const AGENT_DISCONNECT_REASONS = [
  "ping_timeout",
  "revoked",
  "server_shutdown",
  "error",
] as const;

export type AgentDisconnectReason = (typeof AGENT_DISCONNECT_REASONS)[number];

// getEventDisconnectReason returns why an agent connection closed
// (models.AgentEventPayloadReason = "reason"), narrowed to the four
// AgentDisconnectReason* values. Anything else — missing key, historical row,
// a future reason this build does not know — returns undefined rather than a
// raw machine code: the row must never render `ping_timeout` untranslated.
export function getEventDisconnectReason(event: {
  payload?: Record<string, unknown>;
}): AgentDisconnectReason | undefined {
  const reason = event.payload?.reason;
  if (typeof reason !== "string") return undefined;
  return (AGENT_DISCONNECT_REASONS as readonly string[]).includes(reason)
    ? (reason as AgentDisconnectReason)
    : undefined;
}

// getEventSampleError returns the error a paused sample failed with
// (check.sample_unavailable, key "error"), or undefined for any other event
// and for a payload without it.
export function getEventSampleError(event: {
  eventType?: string;
  payload?: Record<string, unknown>;
}): string | undefined {
  if (event.eventType !== "check.sample_unavailable") return undefined;
  const error = event.payload?.error;
  return typeof error === "string" && error.length > 0 ? error : undefined;
}

// getEventChannelName returns the notification channel name captured in the
// event payload (set on org.activation.first_notification_configured events
// emitted after this field was introduced), or undefined for historical
// events that predate it.
export function getEventChannelName(event: {
  payload?: Record<string, unknown>;
}): string | undefined {
  const name = event.payload?.channel_name;
  return typeof name === "string" && name.length > 0 ? name : undefined;
}

// getEventChannelUid returns the notification channel UID captured in the
// event payload, or undefined when absent (historical events, or the
// channel-name lookup failing for any other reason).
export function getEventChannelUid(event: {
  payload?: Record<string, unknown>;
}): string | undefined {
  const uid = event.payload?.channel_uid;
  return typeof uid === "string" && uid.length > 0 ? uid : undefined;
}

// EventFailedLogin is what an auth.login_failed row says about the attempt:
// the account as typed, how many attempts the backend folded into the row,
// and — for admins only, when the email belongs to an org member — that
// member's name (solidping-business#59).
export interface EventFailedLogin {
  email: string;
  count: number;
  memberName?: string;
}

// getEventFailedLogin reads the tried account from payload.email, falling
// back to target_name. Undefined for other event types and for rows that
// carry neither.
export function getEventFailedLogin(event: {
  eventType?: string;
  payload?: Record<string, unknown>;
  targetUserName?: string;
}): EventFailedLogin | undefined {
  if (event.eventType !== "auth.login_failed") return undefined;
  const email =
    typeof event.payload?.email === "string" && event.payload.email.length > 0
      ? event.payload.email
      : typeof event.payload?.target_name === "string"
        ? event.payload.target_name
        : "";
  if (email.length === 0) return undefined;
  const rawCount = event.payload?.count;
  const count = typeof rawCount === "number" && Number.isFinite(rawCount) ? rawCount : 1;
  return {
    email,
    count,
    memberName:
      typeof event.targetUserName === "string" && event.targetUserName.length > 0
        ? event.targetUserName
        : undefined,
  };
}

// EventIntegrationRef names the integration an integration.* audit event is
// about. `uid` is set only while the integration can still exist (never on
// integration.deleted), so callers link only what can be opened.
export interface EventIntegrationRef {
  name: string;
  uid?: string;
}

// getEventIntegration returns the integration an integration.created /
// .updated / .deleted event targets, read from the audit target the backend
// records (audit.PayloadKeyTargetName / PayloadKeyTargetUID). Undefined for
// every other event type and for rows without a target name.
export function getEventIntegration(event: {
  eventType?: string;
  payload?: Record<string, unknown>;
}): EventIntegrationRef | undefined {
  if (!event.eventType?.startsWith("integration.")) return undefined;
  const name = event.payload?.target_name;
  if (typeof name !== "string" || name.length === 0) return undefined;
  const uid = event.payload?.target_uid;
  return {
    name,
    uid:
      event.eventType !== "integration.deleted" && typeof uid === "string" && uid.length > 0
        ? uid
        : undefined,
  };
}

export interface EscalatedTarget {
  type: string;
  uid?: string;
  name?: string;
  onCallUserName?: string;
}

export interface EscalatedDetail {
  stepPosition?: number;
  policyName?: string;
  targets: EscalatedTarget[];
}

// getEscalatedDetail reads what an escalation-policy step paged from an
// incident.escalated payload (names captured at fire time). Rows recorded
// before targets existed yield an empty list; callers fall back to the
// policy name, then to nothing.
export function getEscalatedDetail(event: {
  eventType?: string;
  payload?: Record<string, unknown>;
}): EscalatedDetail | undefined {
  if (event.eventType !== "incident.escalated") return undefined;
  const p = event.payload;
  const str = (v: unknown) => (typeof v === "string" && v.length > 0 ? v : undefined);
  const raw = Array.isArray(p?.targets) ? (p?.targets as unknown[]) : [];
  const targets: EscalatedTarget[] = [];
  for (const item of raw) {
    if (typeof item !== "object" || item === null) continue;
    const t = item as Record<string, unknown>;
    const type = str(t.type);
    if (!type) continue;
    targets.push({
      type,
      uid: str(t.uid),
      name: str(t.name),
      onCallUserName: str(t.on_call_user_name),
    });
  }
  return {
    stepPosition: typeof p?.step_position === "number" ? p.step_position : undefined,
    policyName: str(p?.policy_name),
    targets,
  };
}

// EventMemberDetail is who a member.* event is about and the role(s) it
// records (solidping-business#119).
export interface EventMemberDetail {
  /** The member's display name, when the API resolved one. */
  name?: string;
  /** The account email (payload.email, falling back to target_name). */
  email?: string;
  /** The role before a member.role_changed. */
  previousRole?: string;
  /** The role granted, kept or held when the member was removed. */
  role?: string;
}

// getEventMember reads a member.invited / .joined / .removed / .role_changed
// row: the member's name (targetUserName, resolved by the API from
// payload.target_uid), the email recorded with the event, and the roles.
// Undefined for other event types and for rows that carry none of them.
export function getEventMember(event: {
  eventType?: string;
  payload?: Record<string, unknown>;
  targetUserName?: string;
}): EventMemberDetail | undefined {
  if (!event.eventType?.startsWith("member.")) return undefined;
  const p = event.payload;
  const str = (v: unknown) => (typeof v === "string" && v.length > 0 ? v : undefined);
  const detail: EventMemberDetail = {
    name: str(event.targetUserName),
    email: str(p?.email) ?? str(p?.target_name),
    previousRole: event.eventType === "member.role_changed" ? str(p?.previous_role) : undefined,
    role: str(p?.role),
  };
  return detail.name || detail.email || detail.role ? detail : undefined;
}

// EventPublicationRef is what a statuspage.incident.* event put on a status
// page: the public title readers saw, and the incident behind it.
export interface EventPublicationRef {
  title: string;
  incidentUid?: string;
}

// getEventPublication returns the public title a statuspage.incident.*
// event (published / updated / resolved) carries (`public_title`), with the
// incident it publishes. The backend records the incident in the payload
// (`incident_uid`), not on the event's incidentUid column, so both are read.
// Undefined for other event types and rows without a title.
export function getEventPublication(event: {
  eventType?: string;
  incidentUid?: string;
  payload?: Record<string, unknown>;
}): EventPublicationRef | undefined {
  if (!event.eventType?.startsWith("statuspage.incident.")) return undefined;
  const title = event.payload?.public_title;
  if (typeof title !== "string" || title.length === 0) return undefined;
  const payloadIncident = event.payload?.incident_uid;
  const incidentUid =
    event.incidentUid ||
    (typeof payloadIncident === "string" && payloadIncident.length > 0
      ? payloadIncident
      : undefined);
  return { title, incidentUid };
}

// COMMENT_EVENT_TYPE is the event type for user-authored incident comments.
export const COMMENT_EVENT_TYPE = "incident.comment";

// isCommentEvent reports whether an event is a user-authored incident comment
// (as opposed to a system lifecycle event).
export function isCommentEvent(event: { eventType?: string }): boolean {
  return event.eventType === COMMENT_EVENT_TYPE;
}

// getCommentText returns the comment body from the event payload, or "".
export function getCommentText(event: {
  payload?: Record<string, unknown>;
}): string {
  const text = event.payload?.text;
  return typeof text === "string" ? text : "";
}

// getCommentSource returns where a comment originated, or
// undefined for non-comment events / payloads that predate the field.
export function getCommentSource(event: {
  payload?: Record<string, unknown>;
}): "web" | "slack" | "telegram" | "discord" | undefined {
  const source = event.payload?.source;
  if (source === "slack") return "slack";
  if (source === "telegram") return "telegram";
  if (source === "discord") return "discord";
  if (source === "web") return "web";
  return undefined;
}

// getCommentSlackAuthor returns the Slack author display name captured in the
// payload (falling back to the Slack user ID), or undefined when neither is
// present. Only meaningful for Slack-sourced comments.
export function getCommentSlackAuthor(event: {
  payload?: Record<string, unknown>;
}): string | undefined {
  const name = event.payload?.slackUserName;
  if (typeof name === "string" && name.length > 0) return name;

  const id = event.payload?.slackUserId;
  return typeof id === "string" && id.length > 0 ? id : undefined;
}

// ACK_EVENT_TYPE is the event a successful acknowledgment writes.
export const ACK_EVENT_TYPE = "incident.acknowledged";

// ACK_ACTOR_PAYLOAD_KEYS are the payload keys an `incident.acknowledged`
// event may carry an actor under, most specific identity first.
//
// SNAKE_CASE, deliberately. Every other payload the dashboard reads is
// camelCase (a comment's `slackUserName`), and that mismatch is exactly why
// acknowledgments used to render with no actor at all: the keys the backend
// writes here predate the camelCase convention and cannot be renamed without
// orphaning every historical acknowledgment. Kept in sync with
// server/internal/handlers/incidents/ack_actor.go — change both together.
const ACK_ACTOR_PAYLOAD_KEYS = [
  "slack_username",
  "discord_username",
  "mattermost_username",
  "acknowledged_by_telegram",
  "acknowledged_by_email",
  "acknowledged_by_phone",
  "slack_user_id",
  "discord_user_id",
  "mattermost_user_id",
] as const;

// isAckEvent reports whether an event is an incident acknowledgment.
export function isAckEvent(event: { eventType?: string }): boolean {
  return event.eventType === ACK_EVENT_TYPE;
}

// getAckActor returns the display name of whoever acknowledged, read off the
// event payload. Returns undefined when the payload names nobody — an ack
// performed from the dashboard by a user the payload does not repeat.
export function getAckActor(event: {
  eventType?: string;
  payload?: Record<string, unknown>;
}): string | undefined {
  if (!isAckEvent(event)) return undefined;

  for (const key of ACK_ACTOR_PAYLOAD_KEYS) {
    const value = event.payload?.[key];
    if (typeof value === "string" && value.trim().length > 0) {
      return value.trim();
    }
  }

  return undefined;
}

// getEventVia returns the channel an incident action came from ("web",
// "slack", …), or undefined when the payload predates the key.
export function getEventVia(event: {
  payload?: Record<string, unknown>;
}): string | undefined {
  const via = event.payload?.via;
  return typeof via === "string" && via.length > 0 ? via : undefined;
}

// getEventActorName is the NAME of the human behind an event, or undefined
// when there is no name to give.
//
// Resolution order: the API-resolved actor name (present for events caused by
// a platform user), then the acknowledgment payload's own actor — which is the
// ONLY record of a Slack, Discord or phone acker, since those people have no
// `users` row for actorUid to point at — then the actor's email.
//
// Never falls back to the actor TYPE: a caller that has a localized word for
// "user"/"system" must render that rather than the raw English slug.
export function getEventActorName(event: {
  eventType?: string;
  actorName?: string;
  actorEmail?: string;
  payload?: Record<string, unknown>;
}): string | undefined {
  if (event.actorName && event.actorName.length > 0) return event.actorName;

  const ackActor = getAckActor(event);
  if (ackActor) return ackActor;

  if (event.actorEmail && event.actorEmail.length > 0) return event.actorEmail;

  return undefined;
}

// getEventActorLabel is what an event row's "Actor" column should read: the
// name when one is recoverable, otherwise the coarse actor type. Returns
// undefined when even that is absent, so the caller renders its own
// placeholder.
export function getEventActorLabel(event: {
  eventType?: string;
  actorType?: string;
  actorName?: string;
  actorEmail?: string;
  payload?: Record<string, unknown>;
}): string | undefined {
  return getEventActorName(event) ?? event.actorType ?? undefined;
}
