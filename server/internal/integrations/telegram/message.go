package telegram

import "strings"

// Incident state labels rendered into the alert body. One shape covers the
// whole incident lifecycle because the state is a variable, exactly as the
// single WhatsApp template does.
const (
	StateDown      = "DOWN"
	StateEscalated = "ESCALATED"
	StateResolved  = "RESOLVED"
	// StateAcknowledged is a still-OPEN incident a human has claimed. It is a
	// distinct label rather than a flavor of RESOLVED because the difference —
	// "someone is on it" versus "it is over" — is the whole point of an
	// acknowledgment.
	StateAcknowledged = "ACKNOWLEDGED"
)

// StateEmoji maps an incident state label to its leading emoji. An unknown
// state degrades to the DOWN emoji rather than rendering nothing — an alert
// with no color still has to look like an alert.
//
// These emoji are kept aligned with dash0's per-event-type registry
// (web/dash0/src/components/dashboard/event-display.tsx, EVENT_TYPE_REGISTRY)
// and msteamsbot.go: one emoji per event/state product-wide.
func StateEmoji(state string) string {
	switch state {
	case StateAcknowledged:
		return "✅"
	case StateResolved:
		return "🟢"
	case StateEscalated:
		return "🚨"
	default:
		return "🔴"
	}
}

// AlertParams are the raw, UNESCAPED values for one incident alert. Everything
// here is attacker-adjacent free text (a check name, an incident title, an org
// slug the user chose), so BuildAlertHTML is the single place that escapes
// them. Callers must never pre-escape: double escaping renders "&amp;amp;".
type AlertParams struct {
	// State is one of StateDown / StateEscalated / StateResolved.
	State string
	// Number is the short per-org incident reference rendered as `#42`. Zero
	// omits it (an incident predating the numbers).
	Number int64
	// IncidentUID backs the Acknowledge button's callback_data. Empty renders
	// no button.
	IncidentUID string
	// CheckName is the check (or incident) the alert is about.
	CheckName string
	// Detail is the one-line detail: the incident title, or how long it has
	// been open.
	Detail string
	// OrgSlug is the organization the incident belongs to.
	OrgSlug string
	// QualifyRef renders the headline reference as "#org:42" instead of "#42".
	// Set when the destination chat is linked in more than one organization, so
	// that the reference the reader types back is self-routing.
	QualifyRef bool
	// Targets lists the checks and groups a declared incident covers, already
	// capped ("…, and N more"; spec 2026-12-07-01). Empty renders no line.
	Targets string
	// IncidentURL is the dashboard deep link. NOT rendered into the body —
	// callers attach it as the View button (telegram.IncidentKeyboard)
	// instead, so the message does not say it twice.
	IncidentURL string
}

// BuildAlertHTML renders one incident alert as Telegram parse_mode=HTML.
//
// EVERY interpolated value passes through EscapeHTML here. Telegram rejects the
// entire message when its entities do not parse, so an unescaped '&' in a check
// name would not merely render oddly — it would silently kill alerting for that
// check. This function is the reason that cannot happen.
func BuildAlertHTML(params *AlertParams) string {
	return buildAlertHTML(params, "")
}

// BuildResolvedOriginalHTML renders the replacement body for the FIRST message
// of an incident once it resolves. Editing the original in place stops someone
// scrolling back through the chat from reading a stale red alert as live.
func BuildResolvedOriginalHTML(params *AlertParams) string {
	resolved := *params
	resolved.State = StateResolved

	return buildAlertHTML(&resolved, "✅ ")
}

// buildAlertHTML is the shared renderer. prefix is prepended to the title line.
func buildAlertHTML(params *AlertParams, prefix string) string {
	state := params.State
	if state == "" {
		state = StateDown
	}

	headline := "Incident"

	switch state {
	case StateResolved:
		headline = "Resolved"
	case StateAcknowledged:
		headline = "Acknowledged"
	}

	name := strings.TrimSpace(params.CheckName)
	if name == "" {
		name = "check"
	}

	var body strings.Builder

	body.WriteString("<b>")
	body.WriteString(prefix)
	body.WriteString(StateEmoji(state))
	body.WriteString(" ")
	body.WriteString(headline)

	// The reference, right in the headline: it is what someone types back as
	// `/ack #42` or `/incident #42`, so it has to be readable on a lock screen
	// without opening the message. In a chat linked to several orgs it is
	// org-qualified, because "#42" exists in every one of them.
	if params.Number > 0 {
		body.WriteString(" ")
		body.WriteString(EscapeHTML(incidentRefOf(params.QualifyRef, params.OrgSlug, params.Number)))
	}

	body.WriteString(" — ")
	body.WriteString(EscapeHTML(name))
	body.WriteString("</b>\n\n")

	body.WriteString("<b>Status:</b> ")
	body.WriteString(EscapeHTML(state))
	body.WriteString("\n")

	if detail := strings.TrimSpace(params.Detail); detail != "" {
		body.WriteString("<b>Detail:</b> ")
		body.WriteString(EscapeHTML(detail))
		body.WriteString("\n")
	}

	if targets := strings.TrimSpace(params.Targets); targets != "" {
		body.WriteString("<b>Affects:</b> ")
		body.WriteString(EscapeHTML(targets))
		body.WriteString("\n")
	}

	if org := strings.TrimSpace(params.OrgSlug); org != "" {
		body.WriteString("<b>Org:</b> ")
		body.WriteString(EscapeHTML(org))
		body.WriteString("\n")
	}

	return strings.TrimRight(body.String(), "\n")
}

// BuildLinkedHTML is the in-chat confirmation sent right after a chat is bound
// to a SolidPing account. Naming the org matters: a user who connected the
// wrong account notices instantly rather than three weeks later during an
// outage.
func BuildLinkedHTML(orgSlug string) string {
	return "<b>✅ Connected to SolidPing</b>\n\n" +
		"This chat will now receive alerts for the <b>" + EscapeHTML(orgSlug) + "</b> organization.\n" +
		"Send /stop at any time to disconnect."
}

// BuildNotPagedNoteHTML is appended to the link confirmation when no escalation
// policy pages the member in that org: a connected chat only receives alerts
// once a policy targets the member.
func BuildNotPagedNoteHTML() string {
	return "\n\n⚠️ No escalation policy pages you in this organization yet, " +
		"so this chat will not receive alerts until an admin adds you to one."
}

// BuildTestHTML is the message behind the dashboard's "Test" button. It says
// which way the delivery went, because that is the only thing the test proves:
// the chat is connected and the bot can reach it.
func BuildTestHTML() string {
	return "<b>🔔 Test alert from SolidPing</b>\n\n" +
		"This chat is connected and can receive alerts. " +
		"Nothing is wrong — you pressed Test in your dashboard."
}

// BuildUnlinkedHTML confirms an in-chat opt-out.
func BuildUnlinkedHTML() string {
	return "<b>Disconnected</b>\n\n" +
		"This chat will no longer receive SolidPing alerts. " +
		"Generate a new connect link from your dashboard to reconnect."
}

// BuildExpiredLinkHTML is the reply to an unknown or expired connect token.
//
// It deliberately does NOT distinguish "expired" from "never existed": telling
// an anonymous sender which one it was turns the bot into an oracle for probing
// live tokens.
func BuildExpiredLinkHTML() string {
	return "<b>This link has expired</b>\n\n" +
		"Generate a new connect link from your SolidPing dashboard " +
		"(Account → Notifications) and try again."
}

// BuildGroupNotSupportedHTML is the reply to a connect attempt made from a
// group or channel. It names the fix (start a direct chat) rather than simply
// refusing, because from the user's side the link they clicked did work — it
// just landed somewhere this version cannot use.
func BuildGroupNotSupportedHTML() string {
	return "<b>Not supported here</b>\n\n" +
		"SolidPing alerts go to a direct chat, not to a group. " +
		"Open a private chat with this bot and use your connect link again."
}

// BuildUnknownCommandHTML is the reply to a command the bot does not handle:
// the help text, so the answer names every command that DOES work rather than
// only the one that did not.
func BuildUnknownCommandHTML() string {
	return "I don't know that command.\n\n" + BuildHelpHTML()
}

// BuildSupportStartedHTML confirms that the chat entered support mode. It says
// a person answers, in this chat, and how to leave: without the last part the
// mode would feel like a trap the person cannot get out of.
func BuildSupportStartedHTML() string {
	return "<b>💬 You are talking to the SolidPing team</b>\n\n" +
		"Write your message here: a person will answer in this chat. " +
		"Send /done when you are finished."
}

// BuildSupportAlreadyOpenHTML is the answer to a bare /support while the chat is
// already in support mode.
func BuildSupportAlreadyOpenHTML() string {
	return "You are already talking to the SolidPing team: just write your message here. " +
		"Send /done when you are finished."
}

// BuildSupportClosedHTML confirms that the chat left support mode.
func BuildSupportClosedHTML() string {
	return "<b>Support conversation closed</b>\n\n" +
		"Thanks! Send /support whenever you want to write to us again."
}

// BuildNoSupportOpenHTML is the answer to /done outside support mode.
func BuildNoSupportOpenHTML() string {
	return "There is no open support conversation. " +
		"Send /support followed by your question to write to the SolidPing team."
}

// BuildSupportUnavailableHTML is the answer to /support on an instance without
// a support inbox, or when the conversation could not be opened. It never
// claims a message was delivered when it was not.
func BuildSupportUnavailableHTML() string {
	return "Sorry, support messages can't be received here right now. " +
		"Please try again later."
}

// BuildNotUnderstoodHTML is the answer to plain text outside support mode. The
// bot runs commands; talking to a person is an explicit choice (/support), so a
// stray message is pointed at it instead of silently opening a ticket.
func BuildNotUnderstoodHTML() string {
	return "I only understand commands. " +
		"Send <code>/support your question</code> to write to the SolidPing team, " +
		"or /help for the list of commands."
}
