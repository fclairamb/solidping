package statussubscribers_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/handlers/statussubscribers"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/incidentlinks"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

type freshLinkSetup struct {
	*subSetup
	router *httpx.Router
	sender *fakeSender
	svc    *statussubscribers.Service
}

func newFreshLinkSetup(t *testing.T, withMailer bool, extra ...statussubscribers.Option) *freshLinkSetup {
	t.Helper()

	s := newSubSetup(t)
	sender := &fakeSender{}
	notifier := statussubscribers.NewNotifier(
		s.dbSvc, sender, testFormatter(t), "https://status.example.com", nil, nil, nil, testTokenSecret)

	opts := []statussubscribers.Option{}
	if withMailer {
		opts = append(opts, statussubscribers.WithLinkMailer(notifier))
	}

	opts = append(opts, extra...)

	svc := statussubscribers.NewService(s.dbSvc, nil, testTokenSecret, opts...)

	cfg := &config.Config{}
	cfg.Server.BaseURL = "https://status.example.com"

	formatter, err := email.NewFormatter()
	require.NoError(t, err)

	handler := statussubscribers.NewHandler(svc, s.dbSvc, sender, formatter, cfg)
	router := httpx.New()
	router.GET("/api/v1/public/status-subscribers/unsubscribe", handler.Unsubscribe)
	router.POST("/api/v1/public/status-subscribers/unsubscribe/fresh-link", handler.SendFreshLink)

	return &freshLinkSetup{subSetup: s, router: router, sender: sender, svc: svc}
}

func (f *freshLinkSetup) expiredToken(t *testing.T, pageUID, subUID string) string {
	t.Helper()

	token, err := incidentlinks.SignStatusSubscriberLink(t.Context(), testTokenSecret, pageUID, subUID,
		time.Now().Add(-time.Hour))
	require.NoError(t, err)

	return token
}

func (f *freshLinkSetup) request(t *testing.T, method, path string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()

	return f.requestFrom(t, "", method, path, form)
}

// requestFrom is request with the peer address set to remoteAddr ("" keeps
// httptest's default).
func (f *freshLinkSetup) requestFrom(
	t *testing.T, remoteAddr, method, path string, form url.Values,
) *httptest.ResponseRecorder {
	t.Helper()

	var body *bytes.Buffer
	if form != nil {
		body = bytes.NewBufferString(form.Encode())
	} else {
		body = &bytes.Buffer{}
	}

	req := httptest.NewRequestWithContext(t.Context(), method, path, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}

	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	}

	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)

	return rec
}

// TestExpiredUnsubscribeLinkOffersAFreshOne is the expired-link page of the
// status-page subscriber links (spec 2026-12-20-02).
func TestExpiredUnsubscribeLinkOffersAFreshOne(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newFreshLinkSetup(t, true)

	confirmedSubscriber(t, f.subSetup, "reader@example.com")

	res := f.subscribe(t, "other@example.com")
	expired := f.expiredToken(t, f.page.UID, res.Subscriber.UID)

	// The expired link lands on a page with a "send me a new link" form, and
	// unsubscribes nobody.
	rec := f.request(t, http.MethodGet,
		"/api/v1/public/status-subscribers/unsubscribe?token="+url.QueryEscape(expired), nil)
	r.Equal(http.StatusGone, rec.Code)
	r.Contains(rec.Body.String(), `data-testid="fresh-link-button"`)
	r.Contains(rec.Body.String(), "Send me a new link")

	still, err := f.dbSvc.GetSubscriber(t.Context(), f.page.UID, res.Subscriber.UID)
	r.NoError(err)
	r.NotNil(still)

	// The button mails a fresh link to the subscriber's own address.
	rec = f.request(t, http.MethodPost, "/api/v1/public/status-subscribers/unsubscribe/fresh-link",
		url.Values{"token": {expired}})
	r.Equal(http.StatusOK, rec.Code)
	r.Contains(rec.Body.String(), "Check your inbox")

	msgs := f.sender.sent()
	r.Len(msgs, 1)
	r.Equal([]string{"other@example.com"}, msgs[0].Recipients.To)

	const marker = "/api/v1/public/status-subscribers/unsubscribe?token="

	idx := strings.Index(msgs[0].Text, marker)
	r.GreaterOrEqual(idx, 0, "the mail carries a fresh unsubscribe link")

	fresh := msgs[0].Text[idx+len(marker):]
	if end := strings.IndexAny(fresh, " \n\r\"<"); end >= 0 {
		fresh = fresh[:end]
	}

	freshToken, err := url.QueryUnescape(fresh)
	r.NoError(err)

	_, err = f.svc.Unsubscribe(t.Context(), freshToken)
	r.NoError(err)
}

func TestFreshLinkAnswersTheSameForAnyToken(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newFreshLinkSetup(t, true)

	for _, token := range []string{"", "bogus", "not.signed", "k0~a.b"} {
		rec := f.request(t, http.MethodPost, "/api/v1/public/status-subscribers/unsubscribe/fresh-link",
			url.Values{"token": {token}})
		r.Equal(http.StatusOK, rec.Code)
		r.Contains(rec.Body.String(), "Check your inbox")
	}

	r.Empty(f.sender.sent(), "nothing is mailed for a token that names nobody")
}

func TestExpiredLinkWithoutMailerIsAPlainExpiredPage(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newFreshLinkSetup(t, false)

	res := f.subscribe(t, "reader@example.com")
	expired := f.expiredToken(t, f.page.UID, res.Subscriber.UID)

	rec := f.request(t, http.MethodGet,
		"/api/v1/public/status-subscribers/unsubscribe?token="+url.QueryEscape(expired), nil)
	r.Equal(http.StatusBadRequest, rec.Code)
	r.Contains(rec.Body.String(), "Link expired")
	r.NotContains(rec.Body.String(), "fresh-link-button")

	r.ErrorIs(f.svc.SendFreshUnsubscribeLink(t.Context(), expired, ""), statussubscribers.ErrInvalidToken)
}

// TestSignedTokenIsNeverRescuedByTheStoredHash: the hash the DB keeps of the
// first token would otherwise outlive its expiry and its key's revocation.
func TestSignedTokenIsNeverRescuedByTheStoredHash(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newFreshLinkSetup(t, true)
	ctx := t.Context()

	res := f.subscribe(t, "reader@example.com")
	first := res.Subscriber.UnsubscribeToken

	// Signed by a key the ring no longer has: invalid, whatever the hash says.
	revoked := statussubscribers.NewService(f.dbSvc, nil, signingkeys.Static([]byte("another-secret")))

	_, err := revoked.ResolveUnsubscribeToken(ctx, first)
	r.ErrorIs(err, statussubscribers.ErrInvalidToken)

	// A genuine one resolves.
	sub, err := f.svc.ResolveUnsubscribeToken(ctx, first)
	r.NoError(err)
	r.Equal(res.Subscriber.UID, sub.UID)

	// Expired: ErrTokenExpired with the subscriber, and no unsubscription.
	expired := f.expiredToken(t, f.page.UID, res.Subscriber.UID)
	sub, err = f.svc.ResolveUnsubscribeToken(ctx, expired)
	r.ErrorIs(err, statussubscribers.ErrTokenExpired)
	r.Equal(res.Subscriber.UID, sub.UID)

	_, err = f.svc.Unsubscribe(ctx, expired)
	r.ErrorIs(err, statussubscribers.ErrTokenExpired)

	// A token for a subscriber that no longer exists.
	gone := f.expiredToken(t, f.page.UID, "no-such-subscriber")
	_, err = f.svc.ResolveUnsubscribeToken(ctx, gone)
	r.ErrorIs(err, statussubscribers.ErrInvalidToken)
}

const freshLinkPath = "/api/v1/public/status-subscribers/unsubscribe/fresh-link"

func (f *freshLinkSetup) askFreshLink(t *testing.T, remoteAddr, token string) *httptest.ResponseRecorder {
	t.Helper()

	return f.requestFrom(t, remoteAddr, http.MethodPost, freshLinkPath, url.Values{"token": {token}})
}

// TestFreshLinkIsMailedOncePerHour is the regression of spec 2026-12-21-01:
// one genuine expired token used to mail its subscriber on every request.
// Over budget nothing is sent, and the answer is the one of a sent mail.
func TestFreshLinkIsMailedOncePerHour(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newFreshLinkSetup(t, true)

	res := f.subscribe(t, "reader@example.com")
	expired := f.expiredToken(t, f.page.UID, res.Subscriber.UID)

	sent := f.askFreshLink(t, "", expired)
	r.Equal(http.StatusOK, sent.Code)
	r.Contains(sent.Body.String(), "Check your inbox")
	r.Len(f.sender.sent(), 1)

	throttled := f.askFreshLink(t, "", expired)
	r.Len(f.sender.sent(), 1, "a second request inside the hour sends nothing")
	r.Equal(sent.Code, throttled.Code)
	r.Equal(sent.Body.String(), throttled.Body.String(), "the answer says nothing about the budget")

	// Another subscriber of the same page still gets theirs.
	other := f.subscribe(t, "other@example.com")
	f.askFreshLink(t, "", f.expiredToken(t, f.page.UID, other.Subscriber.UID))
	r.Len(f.sender.sent(), 2)
}

// TestFreshLinkRefusesALiveToken: a link that still works earns no mail, and
// the answer is the same as for an expired one.
func TestFreshLinkRefusesALiveToken(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	f := newFreshLinkSetup(t, true)

	res := f.subscribe(t, "reader@example.com")
	live := res.Subscriber.UnsubscribeToken
	r.NotEmpty(live)

	rec := f.askFreshLink(t, "", live)
	r.Equal(http.StatusOK, rec.Code)
	r.Contains(rec.Body.String(), "Check your inbox")
	r.Empty(f.sender.sent(), "a live token gets no mail")

	r.NoError(f.svc.SendFreshUnsubscribeLink(t.Context(), live, ""))
	r.Empty(f.sender.sent())

	// The live link still unsubscribes.
	_, err := f.svc.Unsubscribe(t.Context(), live)
	r.NoError(err)
}

// TestFreshLinkPerIPBudget: one client IP stops getting mails sent past its
// budget, whichever subscribers it names; another IP is not affected.
func TestFreshLinkPerIPBudget(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	const ipLimit = 3

	budget := config.DefaultStatusSubscribersConfig()
	budget.FreshLinkPerIPPerHour = ipLimit
	f := newFreshLinkSetup(t, true, statussubscribers.WithConfirmBudget(budget))

	tokens := make([]string, 0, ipLimit+2)

	for i := range ipLimit + 2 {
		res := f.subscribe(t, fmt.Sprintf("reader%d@example.com", i))
		tokens = append(tokens, f.expiredToken(t, f.page.UID, res.Subscriber.UID))
	}

	var first *httptest.ResponseRecorder

	for i := range ipLimit + 1 {
		rec := f.askFreshLink(t, "198.51.100.7:4000", tokens[i])
		if first == nil {
			first = rec
		}

		r.Equal(first.Code, rec.Code)
		r.Equal(first.Body.String(), rec.Body.String())
	}

	r.Len(f.sender.sent(), ipLimit, "the IP gets no mail past its budget")

	// The refused subscriber's own budget was not spent: from another IP
	// it is mailed, as is a new one.
	f.askFreshLink(t, "203.0.113.9:4000", tokens[ipLimit])
	f.askFreshLink(t, "203.0.113.9:4000", tokens[ipLimit+1])
	r.Len(f.sender.sent(), ipLimit+2)
}

// TestFreshLinkPerPageBudget caps what one status page sends across subscribers.
func TestFreshLinkPerPageBudget(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	budget := config.DefaultStatusSubscribersConfig()
	budget.FreshLinkPerPagePerHour = 1
	f := newFreshLinkSetup(t, true, statussubscribers.WithConfirmBudget(budget))

	for i := range 3 {
		res := f.subscribe(t, fmt.Sprintf("reader%d@example.com", i))
		f.askFreshLink(t, fmt.Sprintf("198.51.100.%d:4000", i+1),
			f.expiredToken(t, f.page.UID, res.Subscriber.UID))
	}

	r.Len(f.sender.sent(), 1)
}
