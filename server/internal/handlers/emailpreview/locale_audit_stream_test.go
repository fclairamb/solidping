package emailpreview

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n"
)

// auditStreamErrorLine is, per language, the line that introduces the last
// error of a failing stream.
//
//nolint:gochecknoglobals // read-only test table.
var auditStreamErrorLine = map[string]string{
	"en":    "The last attempt reported:",
	"fr":    "La dernière tentative a renvoyé :",
	"de":    "Der letzte Versuch meldete:",
	"es":    "El último intento devolvió:",
	"pt-BR": "A última tentativa retornou:",
	"pt-PT": "A última tentativa devolveu:",
	"ru":    "Последняя попытка вернула:",
	// zh: read from the catalog (no Han literal in Go), checked against English below.
}

// TestAlerts_AuditStreamFailingInEveryLanguage: the failing notice shows the
// error, its status and the link in every language, and never a query string
// of the receiver URL; the reminder says how long it has been failing.
func TestAlerts_AuditStreamFailingInEveryLanguage(t *testing.T) {
	t.Parallel()

	formatter, err := email.NewFormatter()
	require.NoError(t, err)

	for _, lang := range i18n.Supported() {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			loc := i18n.New(lang, alertsZone)
			data := auditstream.FailingEmailData("Acme SIEM", "webhook",
				auditstream.RedactURL("https://user:pw@siem.acme.com/collector?token=s3cret"),
				fixtureAlertTime(time.December, 3, 9, 12), "webhook request failed: status 503: busy", 503, 1000, true,
				0, 2, 9*24*time.Hour, auditStreamFixtureURL)
			data[keyOrgName] = fixtureOrgName

			subject, html, text, err := formatter.Format(email.TemplateAuditStreamFailing, loc, data)
			r.NoError(err)
			r.Contains(subject, "Acme SIEM")
			errorLine, ok := auditStreamErrorLine[lang]
			if !ok {
				errorLine = loc.T("alerts.auditStreamFailing.lastError")
				r.NotEqual(i18n.English.T("alerts.auditStreamFailing.lastError"), errorLine)
			}

			r.Contains(text, errorLine+"\n\n  webhook request failed: status 503: busy")
			r.Contains(text, "HTTP 503")
			r.Contains(text, auditStreamFixtureURL)
			r.Contains(html, auditStreamFixtureURL)
			r.Contains(text, loc.Duration(9*24*time.Hour), "the reminder says how long")
			r.Contains(text, loc.T("alerts.auditStreamFailing.retentionForever"))
			r.Contains(text, loc.T("alerts.auditStreamFailing.waitingMore", "count", 1000))

			for _, body := range []string{text, html} {
				r.NotContains(body, "token")
				r.NotContains(body, "s3cret")
				r.NotContains(body, "user:pw")
			}
		})
	}
}

// TestAlerts_AuditStreamRecoveredReportsLoss: the recovery notice says when
// events were lost to retention, and how many were late beyond the cap.
func TestAlerts_AuditStreamRecoveredReportsLoss(t *testing.T) {
	t.Parallel()

	formatter, err := email.NewFormatter()
	require.NoError(t, err)

	for _, lang := range i18n.Supported() {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)

			loc := i18n.New(lang, alertsZone)
			data := auditstream.RecoveredEmailData("Acme SIEM", "webhook", "",
				fixtureAlertTime(time.December, 3, 9, 12), fixtureAlertTime(time.December, 4, 14, 40),
				1000, true, true, auditStreamFixtureURL)
			data[keyOrgName] = fixtureOrgName

			_, html, text, err := formatter.Format(email.TemplateAuditStreamRecovered, loc, data)
			r.NoError(err)
			r.Contains(text, loc.T("alerts.auditStreamRecovered.lost"))
			r.Contains(text, loc.T("alerts.auditStreamRecovered.lateMore", "count", 1000))
			r.Contains(html, auditStreamFixtureURL)
		})
	}
}
