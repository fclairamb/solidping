package incidents_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/incidentlinks"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

const ackHandlerTestSecret = "ack-handler-test-secret"

// ackHandlerFixture bundles an in-memory db.Service with an org, a check, and
// an unacknowledged incident, wired behind a real router so tests hit
// AcknowledgeIncidentByLink exactly the way a mail client's browser
// navigation would (through routing, not by calling the Go method directly).
type ackHandlerFixture struct {
	dbSvc    *sqlite.Service
	org      *models.Organization
	check    *models.Check
	incident *models.Incident
}

func newAckHandlerFixture(t *testing.T) *ackHandlerFixture {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	r.NoError(dbSvc.Initialize(ctx))

	org := models.NewOrganization("ack-handler-test-org", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "ack-handler-test-check", "http")
	r.NoError(dbSvc.CreateCheck(ctx, check))

	inc := models.NewIncident(org.UID, check.UID, time.Now().Add(-5*time.Minute), "ack-handler-test incident")
	r.NoError(dbSvc.CreateIncident(ctx, inc))

	return &ackHandlerFixture{dbSvc: dbSvc, org: org, check: check, incident: inc}
}

func newAckTestRouter(f *ackHandlerFixture) *httpx.Router {
	jobs := jobsvc.NewService(f.dbSvc.DB(), f.dbSvc, notifier.NewLocalEventNotifier(), nil)
	svc := incidents.NewService(f.dbSvc, jobs, clock.Real{}, nil)

	cfg := &config.Config{Auth: config.AuthConfig{LinkKeys: signingkeys.Static([]byte(ackHandlerTestSecret))}}
	handler := incidents.NewHandler(svc, cfg)

	router := httpx.New()
	router.GET("/orgs/:org/incidents/:uid/ack", handler.AcknowledgeIncidentByLink)

	return router
}

func doAckRequest(t *testing.T, router *httpx.Router, path string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	return rec
}

// TestHandler_AcknowledgeIncidentByLink_UnsubscribeTokenRejected is the
// handler-level companion (reverse direction) to
// unsubscribe.TestHandler_OneClickUnsubscribe_AckTokenRejected and to
// incidentlinks.TestPurposeSeparation_UnsubscribeTokenRejectedByVerify:
// spec 2026-07-05-10's acceptance criterion 5 requires BOTH cross-purpose
// directions be rejected, not just verified at the incidentlinks.verify()
// unit level. A validly-signed unsubscribe-purpose token must never be
// accepted by the ack endpoint just because it carries a correct HMAC over
// the same secret.
//
// This depends on handler.go's errors.Is(err, ErrAckTokenPurposeMismatch)
// branch (handler.go ~L214-223) bucketing ErrPurposeMismatch into the same
// 400 "invalid" HTML page as a tampered/malformed token. Without that
// branch, VerifyAckToken's ErrPurposeMismatch would fall through to the
// `default` case and this test would observe 500, not 400 — so the 400
// assertion here genuinely exercises the purpose-check, not just "any
// rejection".
func TestHandler_AcknowledgeIncidentByLink_UnsubscribeTokenRejected(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newAckHandlerFixture(t)
	router := newAckTestRouter(f)

	unsubToken := incidentlinks.SignUnsubscribe(
		[]byte(ackHandlerTestSecret), f.org.Slug, "alice@example.com", f.check.UID, time.Now().Add(time.Hour))

	rec := doAckRequest(t, router, "/orgs/"+f.org.Slug+"/incidents/"+f.incident.UID+"/ack?token="+unsubToken)
	r.Equal(http.StatusBadRequest, rec.Code, "an unsubscribe token must never be accepted by the ack endpoint")

	got, err := f.dbSvc.GetIncident(t.Context(), f.org.UID, f.incident.UID)
	r.NoError(err)
	r.Nil(got.AcknowledgedAt, "a rejected token must not acknowledge the incident as a side effect")
	r.Nil(got.AcknowledgedBy)
}

// TestHandler_AcknowledgeIncidentByLink_ValidAckToken is the positive-path
// sibling: a correctly-purposed, validly-signed ack token for this exact
// incident succeeds and does record the acknowledgement. Kept alongside the
// purpose-mismatch test so a future refactor can't satisfy the 400 assertion
// above by making the endpoint reject everything.
func TestHandler_AcknowledgeIncidentByLink_ValidAckToken(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newAckHandlerFixture(t)
	router := newAckTestRouter(f)

	ackToken := incidentlinks.Sign(
		[]byte(ackHandlerTestSecret), f.incident.UID, "alice@example.com", time.Now().Add(time.Hour))

	rec := doAckRequest(t, router, "/orgs/"+f.org.Slug+"/incidents/"+f.incident.UID+"/ack?token="+ackToken)
	r.Equal(http.StatusOK, rec.Code)

	got, err := f.dbSvc.GetIncident(t.Context(), f.org.UID, f.incident.UID)
	r.NoError(err)
	r.NotNil(got.AcknowledgedAt, "a valid ack token must acknowledge the incident")
}

// TestHandler_AcknowledgeIncidentByLink_TamperedToken confirms a corrupted
// signature is rejected the same way (400), consistent with the neighboring
// unsubscribe handler's tampered-token coverage.
func TestHandler_AcknowledgeIncidentByLink_TamperedToken(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newAckHandlerFixture(t)
	router := newAckTestRouter(f)

	ackToken := incidentlinks.Sign(
		[]byte(ackHandlerTestSecret), f.incident.UID, "alice@example.com", time.Now().Add(time.Hour))
	tampered := ackToken[:len(ackToken)-4] + "abcd"

	rec := doAckRequest(t, router, "/orgs/"+f.org.Slug+"/incidents/"+f.incident.UID+"/ack?token="+tampered)
	r.Equal(http.StatusBadRequest, rec.Code)

	got, err := f.dbSvc.GetIncident(t.Context(), f.org.UID, f.incident.UID)
	r.NoError(err)
	r.Nil(got.AcknowledgedAt)
}

// TestHandler_AcknowledgeIncidentByLink_SuccessPageRedirectsToIncident is the
// end-to-end companion to the ack_html.go unit tests: it drives the real
// route (through routing, with a real DB-backed org/incident) and asserts
// the rendered success page's redirect URL is built from this exact org
// slug + incident UID, per spec 2026-07-08-03.
func TestHandler_AcknowledgeIncidentByLink_SuccessPageRedirectsToIncident(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newAckHandlerFixture(t)
	router := newAckTestRouter(f)

	ackToken := incidentlinks.Sign(
		[]byte(ackHandlerTestSecret), f.incident.UID, "alice@example.com", time.Now().Add(time.Hour))

	rec := doAckRequest(t, router, "/orgs/"+f.org.Slug+"/incidents/"+f.incident.UID+"/ack?token="+ackToken)
	r.Equal(http.StatusOK, rec.Code)

	body := rec.Body.String()
	wantURL := "/d/orgs/" + f.org.Slug + "/incidents/" + f.incident.UID
	r.Contains(body, `href="`+wantURL+`"`, "the 'go now' link must point at this exact org/incident")
	r.Contains(body, `content="3;url=`+wantURL+`"`, "the no-JS meta-refresh fallback must be present")
	r.Contains(body, `var url="`+wantURL+`"`, "the countdown script must redirect to this exact org/incident")
	r.Contains(body, "window.location.replace(url)")
}

// TestHandler_AcknowledgeIncidentByLink_ExpiredTokenNoRedirect confirms the
// expired-link page never carries the redirect countdown or meta-refresh —
// only the success page should auto-redirect.
func TestHandler_AcknowledgeIncidentByLink_ExpiredTokenNoRedirect(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newAckHandlerFixture(t)
	router := newAckTestRouter(f)

	expiredToken := incidentlinks.Sign(
		[]byte(ackHandlerTestSecret), f.incident.UID, "alice@example.com", time.Now().Add(-time.Hour))

	rec := doAckRequest(t, router, "/orgs/"+f.org.Slug+"/incidents/"+f.incident.UID+"/ack?token="+expiredToken)
	r.Equal(http.StatusGone, rec.Code)

	body := rec.Body.String()
	r.NotContains(body, "<script>")
	r.NotContains(body, "meta http-equiv=\"refresh\"")
	r.NotContains(body, "/d/orgs/", "expired page must not leak a redirect URL")

	got, err := f.dbSvc.GetIncident(t.Context(), f.org.UID, f.incident.UID)
	r.NoError(err)
	r.Nil(got.AcknowledgedAt, "an expired token must not acknowledge the incident as a side effect")
}

// TestHandler_AcknowledgeIncidentByLink_PageLanguage drives the real route:
// a token that does not verify follows the browser's Accept-Language, and a
// verified token follows the recipient's account over the browser.
func TestHandler_AcknowledgeIncidentByLink_PageLanguage(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newAckHandlerFixture(t)
	router := newAckTestRouter(f)

	hans := models.NewUser("hans@example.com")
	hans.Preferences = &models.UserPreferences{Locale: "de", Timezone: "Europe/Berlin"}
	r.NoError(f.dbSvc.CreateUser(t.Context(), hans))

	base := "/orgs/" + f.org.Slug + "/incidents/" + f.incident.UID + "/ack"

	get := func(path, acceptLanguage string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("Accept-Language", acceptLanguage)

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		return rec
	}

	// No token: the browser decides.
	rec := get(base, "fr-FR,fr;q=0.9")
	r.Equal(http.StatusBadRequest, rec.Code)
	r.Contains(rec.Body.String(), `<html lang="fr">`)
	r.Contains(rec.Header().Values("Vary"), "Accept-Language")

	// Positive control: an English browser gets the English page.
	rec = get(base, "en-US")
	r.Contains(rec.Body.String(), `<html lang="en">`)

	// A verified token: the account's German beats the French browser.
	ackToken := incidentlinks.Sign(
		[]byte(ackHandlerTestSecret), f.incident.UID, "hans@example.com", time.Now().Add(time.Hour))

	rec = get(base+"?token="+ackToken, "fr-FR,fr;q=0.9")
	r.Equal(http.StatusOK, rec.Code)
	r.Contains(rec.Body.String(), `<html lang="de">`)
}
