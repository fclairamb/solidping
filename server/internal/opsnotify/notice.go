// Package opsnotify is the instance-level "tell an operator" transport.
//
// It generalizes what the platform watchdog (spec 2026-08-24-10) already did
// for its hourly digest: deliver one free-text notice to a chosen user through
// that user's OWN enabled notification routes (`user_notification_routes` →
// `user_contacts`), across every organization they belong to, deduplicated by
// destination. No new medium, no hardcoded webhook — operators already
// maintain their contact preferences for incident paging, and instance events
// inherit them.
//
// # Why this package is a leaf, and why DeliverToUser takes Deps
//
// The originating spec sketched `DeliverToUser(ctx, jctx *jobdef.JobContext,
// …)`. That signature is unreachable: `jobs/jobdef` imports `app/services`,
// whose Registry holds a `*support.Service`, and `internal/support` is one of
// the two packages that must be able to RAISE a notice. Importing jobdef here
// would close `support → opsnotify → jobdef → services → support`. The same
// argument rules out importing `integrations/slack` (which imports
// `handlers/auth`, the other raiser).
//
// So this package stays a leaf and takes its media as closures on Deps.
// `internal/opsnotifywire` builds those closures from the service registry.
package opsnotify

import "github.com/fclairamb/solidping/server/internal/i18n"

// Event vocabulary. These strings are persisted inside the
// `operator_notifications` system parameter and are the `event` metric label,
// so they are part of the contract: renaming one silently unsubscribes every
// operator who had it selected.
const (
	// EventSupportMessage fires when an INBOUND support message is captured.
	// Outbound operator replies deliberately do not fire it: a colleague
	// answering is not an event anyone needs to be paged for.
	EventSupportMessage = "support.message"
	// EventUserRegistered fires once per new `users` row, whatever the signup
	// method — password, any OAuth/OIDC/SAML/LDAP provider, or accepting an
	// invitation.
	EventUserRegistered = "user.registered"
	// EventSMSDestinationProbing fires when one organization's SMS sends hit
	// the instance country allow-list several times within minutes (spec
	// 2026-11-15-01): the signature of SMS pumping / IRSF probing. At most once
	// per organization per hour.
	EventSMSDestinationProbing = "sms.destination_probing"
	// EventAuditStreamFailing fires when a server-wide audit stream stays
	// down (1 hour, then 24 hours, then weekly), when it recovers, and when
	// events were deleted before it could deliver them (spec 2026-12-16-07).
	EventAuditStreamFailing = "audit_stream.failing"
	// EventWatchdogDigest is the platform watchdog's hourly digest. It is NOT
	// subscribable through operator notifications — the watchdog has its own
	// `platform_watchdog` recipient list — but it travels this transport, so
	// it needs a label of its own to stay distinguishable in the metrics.
	EventWatchdogDigest = "watchdog.digest"
	// EventWatchdogRegion is a region sweep transition (spec 2026-09-25-03):
	// a cloud region went dark or stalled, or recovered. Same recipient list
	// and the same exclusion as the digest — deliverable, never subscribable.
	EventWatchdogRegion = "watchdog.region"
	// EventTest is the "Send me a test" button. Same exclusion as the digest:
	// deliverable, never subscribable.
	EventTest = "test"
)

// SubscribableEvents is the set an operator may subscribe a recipient to, in
// the order the dashboard renders them.
//
// The watchdog digest and the test notice are absent on purpose: subscribing
// to them would either duplicate `platform_watchdog` or mean nothing.
func SubscribableEvents() []string {
	return []string{EventSupportMessage, EventUserRegistered, EventSMSDestinationProbing, EventAuditStreamFailing}
}

// IsSubscribableEvent reports whether an event may appear in a recipient's
// `events` list.
func IsSubscribableEvent(event string) bool {
	for _, known := range SubscribableEvents() {
		if known == event {
			return true
		}
	}

	return false
}

// Notice is one thing an operator is told about.
//
// It is deliberately medium-agnostic plain text: every renderer in this
// package turns it into the shape its medium accepts (an email body, escaped
// Telegram HTML, a Slack DM, a push title+body, a truncated SMS). Nothing here
// may carry markup — bodies are attacker-influenced (a support message is
// literally typed by a stranger) and must never be interpolated as such.
type Notice struct {
	// Event is one of the constants above. It is the metric label and the
	// subscription key.
	Event string
	// Subject is one line: the email subject, the push title, the SMS lead.
	Subject string
	// Body is multi-line plain text.
	Body string
	// URL deep-links into the dashboard. May be empty.
	URL string
	// AboutUserUID names the user this notice is ABOUT — never the recipient.
	//
	// It exists because the landing organization of a brand-new account is not
	// knowable at the moment the account is created: every signup path (each
	// OAuth/OIDC/SAML/LDAP find-or-create, the password confirmation, invite
	// acceptance) inserts the `users` row BEFORE the membership. Resolving it
	// at DELIVERY time, one queue hop later, is what makes "…in organization
	// acme" true rather than a guess, and it keeps the single account-creation
	// chokepoint free of an org parameter no caller could fill in honestly.
	//
	// Optional: empty means "this notice is not about a user".
	AboutUserUID string
	// Localized is the notice in structured form, from which the email is
	// written in the recipient's language and timezone (spec 2026-10-21-01,
	// decision 11). Every other medium sends Subject and Body, the English
	// text, unchanged. Nil (a notice queued before the upgrade): the email is
	// Subject and Body too.
	Localized Localizer
}

// noticeText is the plain-text rendering shared by Slack and Discord: the
// body, then the deep link when there is one.
func (n *Notice) noticeText() string {
	return withURL(n.Body, n.URL)
}

// emailCopy is the subject and text of the email to one reader (loc), and the
// locale they are written in: the reader's when the notice has a structured
// form, English otherwise (its Subject and Body, as before the upgrade).
func (n *Notice) emailCopy(loc i18n.Locale) (string, string, i18n.Locale) {
	if n.Localized == nil {
		return n.Subject, withURL(n.Body, n.URL), i18n.English
	}

	subject, body := n.Localized.Localize(loc)

	return subject, withURL(body, n.URL), loc
}

// withURL appends the deep link, when there is one, to a plain-text body.
func withURL(body, url string) string {
	if url == "" {
		return body
	}

	return body + "\n\n" + url
}
