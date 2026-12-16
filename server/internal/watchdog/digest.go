package watchdog

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/i18n"
)

// DigestTag starts every digest subject, in every language: an operator's
// mail filter matches on it (the region sweep's notices share it).
const DigestTag = "[SolidPing watchdog] "

// Digest is ONE message per run, never one per anomaly. A watchdog that sends
// a message per anomaly is a watchdog that gets muted the first time a region
// strands 400 jobs.
type Digest struct {
	Subject string
	Text    string
}

// Empty reports whether there is nothing worth sending.
func (d Digest) Empty() bool {
	return d.Subject == "" && d.Text == ""
}

// BuildDigest renders the notifiable transitions of one run, in English with
// UTC dates: the text every medium but email sends.
//
// Returns an empty digest when nothing transitioned — a run where every
// anomaly is a known, still-ongoing one inside its quiet window sends
// nothing at all, which is the entire point of the transition model.
func BuildDigest(transitions []Transition, report *Report, generatedAt time.Time) Digest {
	if len(NotifiableTransitions(transitions)) == 0 {
		return Digest{}
	}

	subject, text := WriteDigest(i18n.English, FormatDigestTime, transitions, report, generatedAt)

	return Digest{Subject: subject, Text: text}
}

// FormatDigestTime renders a time the way a person reads it: 2026-12-16 17:22 UTC.
func FormatDigestTime(at time.Time) string {
	return at.UTC().Format("2006-01-02 15:04 UTC")
}

// WriteDigest writes the digest of the notifiable transitions in loc's
// language, dates formatted by date. The detectors' own diagnostics (headline,
// detail, remediation, a failed detector's error) are quoted as is.
func WriteDigest(
	loc i18n.Locale, date func(time.Time) string,
	transitions []Transition, report *Report, generatedAt time.Time,
) (string, string) {
	active, resolved := splitTransitions(NotifiableTransitions(transitions))
	subject := digestSubject(loc, active, resolved)

	var body strings.Builder

	body.WriteString(subject + "\n")
	body.WriteString(loc.T("notices.watchdogDigest.generatedAt", "date", date(generatedAt)) + "\n")

	writeActiveSection(&body, loc, date, active)
	writeResolvedSection(&body, loc, date, resolved)
	writeFailureSection(&body, loc, report)

	return subject, body.String()
}

// splitTransitions separates the anomalies that need attention from the
// recoveries, the worst anomalies first.
func splitTransitions(transitions []Transition) ([]Transition, []Transition) {
	active := make([]Transition, 0, len(transitions))
	resolved := make([]Transition, 0, len(transitions))

	for i := range transitions {
		if transitions[i].Kind == TransitionResolved {
			resolved = append(resolved, transitions[i])

			continue
		}

		active = append(active, transitions[i])
	}

	sort.SliceStable(active, func(i, j int) bool {
		return active[i].Anomaly.Severity > active[j].Anomaly.Severity
	})

	return active, resolved
}

// digestSubject is the one line that has to survive being read on a phone
// lock screen: how many problems, and which one when there is only one. The
// body opens with it too, for a medium that shows no subject.
func digestSubject(loc i18n.Locale, active, resolved []Transition) string {
	if len(active) == 0 {
		return DigestTag + loc.Tn("notices.watchdogDigest.allClear", len(resolved))
	}

	critical := 0

	for i := range active {
		if active[i].Anomaly.Severity == SeverityCritical {
			critical++
		}
	}

	subject := DigestTag + loc.Tn("notices.watchdogDigest.anomalies", len(active))
	if len(active) == 1 {
		subject += loc.T("notices.watchdogDigest.subjectTitle", "title", problemTitle(loc, active[0].Fingerprint))
	}

	if critical > 0 {
		subject += loc.Tn("notices.watchdogDigest.critical", critical)
	}

	if len(resolved) > 0 {
		subject += loc.Tn("notices.watchdogDigest.recovered", len(resolved))
	}

	return subject
}

// problemTitle names the problem behind a fingerprint in plain words, from
// its detector ("Checks stopped running"). An unknown detector reads as its
// fingerprint.
func problemTitle(loc i18n.Locale, fingerprint string) string {
	key := "notices.watchdogDigest.title." + detectorOf(fingerprint)
	if !loc.Has(key) {
		return fingerprint
	}

	return loc.T(key)
}

// writeActiveSection renders one block per anomaly: what, how bad, since
// when, and what to do. The fingerprint closes the block, for whoever greps
// the logs or the state entries.
func writeActiveSection(body *strings.Builder, loc i18n.Locale, date func(time.Time) string, active []Transition) {
	if len(active) == 0 {
		return
	}

	body.WriteString("\n" + loc.T("notices.watchdogDigest.anomaliesTitle") + "\n")

	for i := range active {
		anomaly := &active[i].Anomaly

		label := loc.T("notices.watchdogDigest.new")
		if active[i].Kind != TransitionNew {
			label = loc.T("notices.watchdogDigest.stillBroken", "date", date(active[i].FirstSeenAt))
		}

		fmt.Fprintf(body, "\n[%s] %s (%s)\n",
			severityLabel(loc, anomaly.Severity), problemTitle(loc, active[i].Fingerprint), label)
		writeIndented(body, anomaly.Headline)
		writeIndented(body, anomaly.Detail)

		if anomaly.Remediation != "" {
			writeIndented(body, loc.T("notices.watchdogDigest.fix", "remediation", anomaly.Remediation))
		}

		writeIndented(body, loc.T("notices.watchdogDigest.id", "fingerprint", active[i].Fingerprint))
	}
}

// writeIndented writes text indented by two spaces, line by line, and nothing
// for empty text.
func writeIndented(body *strings.Builder, text string) {
	if text == "" {
		return
	}

	for _, line := range strings.Split(text, "\n") {
		body.WriteString("  " + line + "\n")
	}
}

// writeResolvedSection renders the recoveries. They matter as much as the
// anomalies: confirming "the watchdog now sees 0 stranded jobs" is the
// operator's exit criterion after a fix.
func writeResolvedSection(body *strings.Builder, loc i18n.Locale, date func(time.Time) string, resolved []Transition) {
	if len(resolved) == 0 {
		return
	}

	body.WriteString("\n" + loc.T("notices.watchdogDigest.recoveredTitle") + "\n")

	for i := range resolved {
		writeIndented(body, loc.T("notices.watchdogDigest.clearAgain",
			"title", problemTitle(loc, resolved[i].Fingerprint),
			"fingerprint", resolved[i].Fingerprint, "date", date(resolved[i].FirstSeenAt)))
	}
}

// writeFailureSection names the detectors that could not run. A watchdog that
// hides its own blind spots is the bug this spec exists to kill, one level up.
func writeFailureSection(body *strings.Builder, loc i18n.Locale, report *Report) {
	if report == nil || !report.HasFailures() {
		return
	}

	names := make([]string, 0, len(report.Failed))
	for name := range report.Failed {
		names = append(names, name)
	}

	sort.Strings(names)

	body.WriteString("\n" + loc.T("notices.watchdogDigest.failuresTitle") + "\n")

	for _, name := range names {
		fmt.Fprintf(body, "  %s: %v\n", name, report.Failed[name])
	}
}

// severityLabel is the bracketed severity of an anomaly ("CRITICAL"). An
// unknown severity reads as a warning, as Severity.String does.
func severityLabel(loc i18n.Locale, severity Severity) string {
	switch severity {
	case SeverityInfo:
		return loc.T("notices.watchdogDigest.severity.info")
	case SeverityCritical:
		return loc.T("notices.watchdogDigest.severity.critical")
	case SeverityWarning:
		return loc.T("notices.watchdogDigest.severity.warning")
	default:
		return loc.T("notices.watchdogDigest.severity.warning")
	}
}
