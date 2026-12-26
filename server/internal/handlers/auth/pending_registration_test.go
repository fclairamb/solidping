package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

const (
	pendingPassword = "pending-password"
	pendingAddress  = "alice@acme.com"
	takenAddress    = "taken@acme.com"
	accountPassword = "account-password"
)

// pendingWorld is a service that accepts any sign-up and queues its emails.
type pendingWorld struct {
	svc     *Service
	db      db.Service
	ctx     context.Context //nolint:containedctx // test fixture
	handler *Handler
}

func newPendingWorld(t *testing.T) *pendingWorld {
	t.Helper()

	svc, dbSvc, ctx := setupRegistrationLimitService(t, 0)
	t.Cleanup(svc.resendWG.Wait)

	return &pendingWorld{svc: svc, db: dbSvc, ctx: ctx, handler: NewHandler(svc, &config.Config{})}
}

func (w *pendingWorld) register(t *testing.T, address, password string) {
	t.Helper()

	_, err := w.svc.Register(w.ctx, RegisterRequest{Name: "Alice", Email: address, Password: password})
	require.NoError(t, err)
}

// account creates an account signing in with accountPassword.
func (w *pendingWorld) account(t *testing.T, address string) *models.User {
	t.Helper()

	hash, err := passwords.Hash(accountPassword)
	require.NoError(t, err)

	user := models.NewUser(address)
	user.PasswordHash = &hash
	require.NoError(t, w.db.CreateUser(w.ctx, user))

	return user
}

func (w *pendingWorld) login(t *testing.T, identifier, password string) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(LoginRequest{Email: identifier, Password: password})
	require.NoError(t, err)

	return postJSON(w.ctx, t, "/auth/login", string(body), w.handler.Login)
}

// resend asks for the email again and waits for the work done after the answer.
func (w *pendingWorld) resend(t *testing.T, address string) *httptest.ResponseRecorder {
	t.Helper()

	body, err := json.Marshal(ResendConfirmationRequest{Email: address})
	require.NoError(t, err)

	// A fresh network each time: the per-IP limit has its own test.
	require.NoError(t, w.dropKeys(resendIPKeyPrefix))

	rec := postJSON(w.ctx, t, "/auth/resend-confirmation", string(body), w.handler.ResendConfirmation)
	w.svc.resendWG.Wait()

	return rec
}

func (w *pendingWorld) dropKeys(prefix string) error {
	entries, err := w.db.ListStateEntries(w.ctx, nil, prefix)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		if _, err := w.db.DeleteStateEntry(w.ctx, nil, entry.Key); err != nil {
			return err
		}
	}

	return nil
}

// endCooldown makes the last email to address look a minute old.
func (w *pendingWorld) endCooldown(t *testing.T, address string) {
	t.Helper()

	key := resendCooldownKeyPrefix + resendAddressHash(address)

	entry, err := w.db.GetStateEntry(w.ctx, nil, key)
	require.NoError(t, err)
	require.NotNil(t, entry, "an email must have been counted")
	require.WithinDuration(t, time.Now().Add(resendCooldown), *entry.ExpiresAt, 10*time.Second)

	_, err = w.db.DeleteStateEntry(w.ctx, nil, key)
	require.NoError(t, err)
}

func (w *pendingWorld) setExpiry(t *testing.T, key string, expiresAt time.Time) {
	t.Helper()

	bunner, ok := w.db.(interface{ DB() *bun.DB })
	require.True(t, ok)

	_, err := bunner.DB().NewUpdate().Model((*models.StateEntry)(nil)).
		Set("expires_at = ?", expiresAt).Where("key = ?", key).Exec(w.ctx)
	require.NoError(t, err)
}

// emails returns the queued emails to address that use template.
func (w *pendingWorld) emails(t *testing.T, address, template string) []*models.Job {
	t.Helper()

	jobs, err := w.db.ListJobs(w.ctx, nil, 0)
	require.NoError(t, err)

	var found []*models.Job

	for _, job := range jobs {
		to, _ := job.Config["to"].([]any)
		if job.Config["template"] == template && len(to) == 1 && to[0] == address {
			found = append(found, job)
		}
	}

	return found
}

// confirmTokens returns the token of every confirmation link sent to address.
func (w *pendingWorld) confirmTokens(t *testing.T, address string) []string {
	t.Helper()

	jobs := w.emails(t, address, "registration.html")
	tokens := make([]string, 0, len(jobs))

	for _, job := range jobs {
		link, _ := openedTemplateData(t, w.ctx, job.Config)["ConfirmURL"].(string)
		tokens = append(tokens, link[strings.LastIndex(link, "/")+1:])
	}

	return tokens
}

// newToken returns the one token sent to address that is not in known.
func (w *pendingWorld) newToken(t *testing.T, address string, known []string) string {
	t.Helper()

	fresh := slices.DeleteFunc(w.confirmTokens(t, address), func(token string) bool {
		return slices.Contains(known, token)
	})
	require.Len(t, fresh, 1)

	return fresh[0]
}

// wire is everything a client sees of a response.
type wire struct {
	status int
	header http.Header
	body   string
}

func wireOf(rec *httptest.ResponseRecorder) wire {
	return wire{status: rec.Code, header: rec.Header(), body: rec.Body.String()}
}

func TestLoginOfAPendingSignUp(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	w.register(t, "Alice@acme.com", pendingPassword)

	for _, identifier := range []string{"Alice@acme.com", pendingAddress, " ALICE@ACME.COM "} {
		rec := w.login(t, identifier, pendingPassword)
		r.Equal(http.StatusForbidden, rec.Code, identifier)
		r.Equal(string(base.ErrorCodeEmailNotConfirmed), decodeErrorCode(t, rec))
		r.Contains(rec.Body.String(), "Confirm your email address first")
		r.Empty(rec.Header().Values("Set-Cookie"))
	}

	users, err := w.db.ListUsers(w.ctx)
	r.NoError(err)
	r.Empty(users, "a pending sign-up authenticates nobody")

	r.Equal(wireOf(w.login(t, "nobody@acme.com", "wrong-password")), wireOf(w.login(t, pendingAddress, "wrong-password")))

	_, err = w.svc.ConfirmRegistration(w.ctx, w.confirmTokens(t, "Alice@acme.com")[0])
	r.NoError(err)
	r.Equal(http.StatusOK, w.login(t, pendingAddress, pendingPassword).Code)
}

func TestLoginOfAnExpiredPendingSignUp(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	w.register(t, pendingAddress, pendingPassword)
	r.Equal(http.StatusForbidden, w.login(t, pendingAddress, pendingPassword).Code)

	w.setExpiry(t, registrationKey(pendingAddress), time.Now().Add(-time.Hour))

	rec := w.login(t, pendingAddress, pendingPassword)
	r.Equal(http.StatusUnauthorized, rec.Code)
	r.Equal(string(base.ErrorCodeInvalidCredentials), decodeErrorCode(t, rec))
}

// TestSignUpThenSignInIsNoOracle: signing up at an address with a chosen
// password, then signing in with it, answers the same whether or not the
// address already had an account.
func TestSignUpThenSignInIsNoOracle(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)
	owner := w.account(t, takenAddress)

	steps := func(address string) []wire {
		body := `{"email":"` + address + `","password":"` + pendingPassword + `"}`

		return []wire{
			wireOf(postJSON(w.ctx, t, "/auth/register", body, w.handler.Register)),
			wireOf(w.login(t, address, pendingPassword)),
			wireOf(w.login(t, address, "wrong-password")),
		}
	}

	free, taken := steps("free@acme.com"), steps(takenAddress)
	r.Equal(free, taken)
	r.Equal(http.StatusOK, free[0].status)
	r.Equal(http.StatusForbidden, free[1].status)
	r.Equal(http.StatusUnauthorized, free[2].status)

	// The account is untouched, and its owner still signs in.
	unchanged, err := w.db.GetUserByEmail(w.ctx, takenAddress)
	r.NoError(err)
	r.Equal(*owner.PasswordHash, *unchanged.PasswordHash)
	r.Equal(http.StatusOK, w.login(t, takenAddress, accountPassword).Code)
}

func TestLoginPendingLookupFailureKeepsTheRefusal(t *testing.T) {
	t.Parallel()
	w := newPendingWorld(t)
	w.register(t, pendingAddress, pendingPassword)

	fault := installQueryFault(w.db)
	fault.during(t, failingSQL(`FROM "state_entries"`), func() {
		require.Equal(t, http.StatusUnauthorized, w.login(t, pendingAddress, pendingPassword).Code)
	})

	require.Equal(t, http.StatusForbidden, w.login(t, pendingAddress, pendingPassword).Code)
}

func TestLoginWithLDAPWhileASignUpIsPending(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	_, svc, _, ctx := usernameLDAPLogin(t, "(mail=%s)")
	svc.fullCfg.Auth.RegistrationEmailPattern = ".*"

	_, err := svc.Register(ctx, RegisterRequest{Email: pendingAddress, Password: pendingPassword})
	r.NoError(err)

	_, err = svc.Login(ctx, "", pendingAddress, pendingPassword, Context{})
	r.ErrorIs(err, ErrEmailNotConfirmed)

	resp, err := svc.Login(ctx, "", pendingAddress, "directory-password", Context{})
	r.NoError(err)
	r.Equal(pendingAddress, resp.User.Email)
}

// TestLoginAuditHidesAPendingSignUp: the admins of the org named in the request
// must not learn that an address has a pending sign-up.
func TestLoginAuditHidesAPendingSignUp(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	audited := func(pending bool) models.JSONMap {
		f, ctx := newLoginAuditFixture(t)

		if pending {
			f.svc.fullCfg.Auth.RegistrationEmailPattern = ".*"
			_, err := f.svc.Register(ctx, RegisterRequest{Email: pendingAddress, Password: pendingPassword})
			r.NoError(err)
		}

		_, err := f.svc.Login(ctx, f.org.Slug, pendingAddress, pendingPassword, Context{})
		r.Equal(pending, errorIsNotConfirmed(err), "precondition")

		events := listOrgEvents(t, ctx, f.db, f.org.UID, models.EventTypeAuthLoginFailed)
		r.Len(events, 1)

		payload := events[0].Payload
		delete(payload, "first_at")
		delete(payload, "last_at")

		return payload
	}

	r.Equal(audited(false), audited(true))
}

func errorIsNotConfirmed(err error) bool {
	return errors.Is(err, ErrEmailNotConfirmed)
}

// TestResendAnswersTheSameForEveryAddress, with the queued emails as positive
// control: only the pending and taken sign-ups are mailed.
func TestResendAnswersTheSameForEveryAddress(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	const quiet = "account-only@acme.com"

	owner := w.account(t, takenAddress)
	owner.Preferences = &models.UserPreferences{Locale: i18n.LangGerman}
	r.NoError(w.db.UpdateUser(w.ctx, owner.UID, &models.UserUpdate{Preferences: owner.Preferences}))
	w.account(t, quiet)

	for _, address := range []string{pendingAddress, takenAddress} {
		_, err := w.svc.Register(w.ctx, RegisterRequest{
			Email: address, Password: pendingPassword, Locale: i18n.LangFrench, Timezone: "Europe/Paris",
		})
		r.NoError(err)
		w.endCooldown(t, address)
	}

	// The sign-up's notice has left: the queue folds an identical one that is
	// still waiting.
	sent := models.JobStatusSuccess
	first := w.emails(t, takenAddress, "account-exists.html")
	r.Len(first, 1)
	r.NoError(w.db.UpdateJob(w.ctx, first[0].UID, models.JobUpdate{Status: &sent}))

	want := wireOf(w.resend(t, pendingAddress))
	r.Equal(http.StatusOK, want.status)

	for _, address := range []string{
		pendingAddress, // now in cooldown
		"unknown@acme.com", takenAddress, quiet, "not an address", " ",
	} {
		r.Equal(want, wireOf(w.resend(t, address)), address)
	}

	confirmations := w.emails(t, pendingAddress, "registration.html")
	r.Len(confirmations, 2, "the sign-up's and one resend")

	for _, job := range confirmations {
		r.Equal(i18n.LangFrench, job.Config["locale"])
		r.Equal("Europe/Paris", job.Config["timezone"])
	}

	notices := w.emails(t, takenAddress, "account-exists.html")
	r.Len(notices, 2)

	for _, job := range notices {
		r.Equal(i18n.LangGerman, job.Config["locale"], "the account's language, not the sign-up's")
	}

	jobs, err := w.db.ListJobs(w.ctx, nil, 0)
	r.NoError(err)
	r.Len(jobs, 4, "nobody else is mailed")
}

func TestResendRejectsAnInvalidBody(t *testing.T) {
	t.Parallel()
	w := newPendingWorld(t)

	for _, body := range []string{`{`, `{}`} {
		rec := postJSON(w.ctx, t, "/auth/resend-confirmation", body, w.handler.ResendConfirmation)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, body)
	}
}

func TestResendPerAddressLimits(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	w.register(t, pendingAddress, pendingPassword)

	w.resend(t, pendingAddress)
	r.Len(w.confirmTokens(t, pendingAddress), 1, "the sign-up's email just left")

	for i := range resendMaxPerDay {
		w.endCooldown(t, pendingAddress)
		// Another case of the address shares its limits.
		w.resend(t, strings.ToUpper(pendingAddress))
		r.Len(w.confirmTokens(t, pendingAddress), i+2)
	}

	w.endCooldown(t, pendingAddress)
	r.Equal(http.StatusOK, w.resend(t, pendingAddress).Code)
	r.Len(w.confirmTokens(t, pendingAddress), resendMaxPerDay+1, "the sixth resend of the day sends nothing")

	day, err := w.db.GetStateEntry(w.ctx, nil, resendDailyKeyPrefix+resendAddressHash(pendingAddress))
	r.NoError(err)
	r.WithinDuration(time.Now().Add(24*time.Hour), *day.ExpiresAt, time.Minute)
}

func TestResendPerIPLimit(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	send := func(remoteAddr string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(w.ctx, http.MethodPost, "/api/v1/auth/resend-confirmation",
			strings.NewReader(`{"email":"unknown@acme.com"}`))
		req.RemoteAddr = remoteAddr
		// No trusted proxy: a forged header gets no fresh budget.
		req.Header.Set("X-Forwarded-For", "203.0.113."+remoteAddr[len(remoteAddr)-1:])

		rec := httptest.NewRecorder()
		r.NoError(w.handler.ResendConfirmation(rec, req))

		return rec
	}

	for _, port := range []string{"1", "2", "3", "4", "5"} {
		r.Equal(http.StatusOK, send(limitTestIP+":4000"+port).Code)
	}

	rec := send(limitTestIP + ":40006")
	r.Equal(http.StatusTooManyRequests, rec.Code)
	r.Equal(string(base.ErrorCodeRateLimited), decodeErrorCode(t, rec))
	r.Equal("60", rec.Header().Get("Retry-After"))

	r.Equal(http.StatusOK, send(limitTestOtherIP+":40001").Code)
}

func TestConcurrentResendsSendOneEmail(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	w.register(t, pendingAddress, pendingPassword)
	w.endCooldown(t, pendingAddress)

	var group sync.WaitGroup

	for range 6 {
		group.Go(func() { _, _ = w.svc.ResendConfirmation(w.ctx, pendingAddress, "") })
	}

	group.Wait()
	w.svc.resendWG.Wait()

	r.Len(w.confirmTokens(t, pendingAddress), 2)
}

// TestResendOutlivesTheRequest: the email is sent although the request context
// is canceled as soon as the answer is written.
func TestResendOutlivesTheRequest(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	w.register(t, pendingAddress, pendingPassword)
	w.endCooldown(t, pendingAddress)

	ctx, cancel := context.WithCancel(w.ctx)
	_, err := w.svc.ResendConfirmation(ctx, pendingAddress, "")
	r.NoError(err)
	cancel()
	w.svc.resendWG.Wait()

	r.Len(w.confirmTokens(t, pendingAddress), 2)
}

func TestFirstAndResentLinksBothConfirm(t *testing.T) {
	t.Parallel()

	// prepare signs up, resends, and returns the two tokens.
	prepare := func(t *testing.T) (*pendingWorld, string, string) {
		t.Helper()

		w := newPendingWorld(t)
		w.register(t, pendingAddress, pendingPassword)
		first := w.confirmTokens(t, pendingAddress)
		w.endCooldown(t, pendingAddress)
		w.resend(t, pendingAddress)

		return w, first[0], w.newToken(t, pendingAddress, first)
	}

	confirm := func(t *testing.T, w *pendingWorld, token string) int {
		t.Helper()

		return postJSON(w.ctx, t, "/auth/confirm-registration", `{"token":"`+token+`"}`,
			w.handler.ConfirmRegistration).Code
	}

	t.Run("first link", func(t *testing.T) {
		t.Parallel()

		w, first, resent := prepare(t)
		require.Equal(t, http.StatusOK, confirm(t, w, first))
		require.Equal(t, http.StatusGone, confirm(t, w, resent))
	})

	t.Run("resent link", func(t *testing.T) {
		t.Parallel()

		w, first, resent := prepare(t)
		require.Equal(t, http.StatusOK, confirm(t, w, resent))
		require.Equal(t, http.StatusGone, confirm(t, w, first))
	})

	t.Run("a second sign-up voids both", func(t *testing.T) {
		t.Parallel()

		w, first, resent := prepare(t)
		w.register(t, strings.ToUpper(pendingAddress), "another-password")
		require.Equal(t, http.StatusGone, confirm(t, w, first))
		require.Equal(t, http.StatusGone, confirm(t, w, resent))
		require.Equal(t, http.StatusOK, confirm(t, w, w.confirmTokens(t, strings.ToUpper(pendingAddress))[0]))
	})
}

// TestResentLinkExpiresWithTheSignUp: neither the token nor the email promises
// more than what is left of the pending sign-up.
func TestResentLinkExpiresWithTheSignUp(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	w.register(t, pendingAddress, pendingPassword)
	r.Equal("3 days", openedTemplateData(t, w.ctx,
		w.emails(t, pendingAddress, "registration.html")[0].Config)["ExpiresIn"])

	first := w.confirmTokens(t, pendingAddress)
	expiresAt := time.Now().Add(5*time.Hour + 30*time.Minute)
	w.setExpiry(t, registrationKey(pendingAddress), expiresAt)
	w.endCooldown(t, pendingAddress)
	w.resend(t, pendingAddress)

	entry, err := w.db.GetStateEntry(w.ctx, nil,
		registrationTokenKeyPrefix+hashPendingToken(w.newToken(t, pendingAddress, first)))
	r.NoError(err)
	r.WithinDuration(expiresAt, *entry.ExpiresAt, 5*time.Second)

	worded := make([]any, 0, 2)
	for _, job := range w.emails(t, pendingAddress, "registration.html") {
		worded = append(worded, openedTemplateData(t, w.ctx, job.Config)["ExpiresIn"])
	}

	r.ElementsMatch([]any{"3 days", "5 hours"}, worded)

	// Too late to be of any use: nothing is sent.
	w.setExpiry(t, registrationKey(pendingAddress), time.Now().Add(30*time.Second))
	w.endCooldown(t, pendingAddress)
	w.resend(t, pendingAddress)
	r.Len(w.confirmTokens(t, pendingAddress), 2)
}

func TestLinkLifetime(t *testing.T) {
	t.Parallel()

	for lifetime, want := range map[time.Duration]string{
		registrationTTL:               "3 days",
		registrationTTL - time.Second: "71 hours",
		time.Hour:                     "1 hour",
		time.Hour - time.Second:       "59 minutes",
		time.Minute + 10*time.Second:  "1 minute",
		24*time.Hour + 5*time.Minute:  "24 hours",
	} {
		require.Equal(t, want, linkLifetime(i18n.English, lifetime), lifetime)
	}
}

// TestTakenSignUpNeverConfirms: even once the account is gone, the sign-up made
// while it existed gets no link.
func TestTakenSignUpNeverConfirms(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	owner := w.account(t, takenAddress)
	w.register(t, takenAddress, pendingPassword)
	r.NoError(w.db.DeleteUser(w.ctx, owner.UID))
	w.endCooldown(t, takenAddress)
	w.resend(t, takenAddress)

	r.Empty(w.confirmTokens(t, takenAddress))
	r.Len(w.emails(t, takenAddress, "account-exists.html"), 1, "the sign-up's only")
}

func TestSignUpAtAnAgentAddressMailsNobody(t *testing.T) {
	t.Parallel()
	w := newPendingWorld(t)

	integrationUID := "11111111-1111-4111-8111-111111111111"
	agent := models.NewUser("agent@acme.com")
	agent.AgentIntegrationUID = &integrationUID

	w.svc.sendAccountExistsEmail(w.ctx, agent)
	require.Empty(t, w.emails(t, agent.Email, "account-exists.html"))
}

// signUp posts a sign-up from remoteAddr, then marks every queued email sent:
// the queue folds an identical one that is still waiting, which would hide a
// missing cap.
func (w *pendingWorld) signUp(t *testing.T, address, remoteAddr string) wire {
	t.Helper()

	body, err := json.Marshal(RegisterRequest{Email: address, Password: pendingPassword})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(w.ctx, http.MethodPost, "/auth/register", strings.NewReader(string(body)))
	req.RemoteAddr = remoteAddr

	rec := httptest.NewRecorder()
	require.NoError(t, w.handler.Register(rec, req))

	jobs, err := w.db.ListJobs(w.ctx, nil, 0)
	require.NoError(t, err)

	sent := models.JobStatusSuccess
	for _, job := range jobs {
		require.NoError(t, w.db.UpdateJob(w.ctx, job.UID, models.JobUpdate{Status: &sent}))
	}

	return wireOf(rec)
}

// signUpEmails counts the emails of either kind sent to any case of address.
func (w *pendingWorld) signUpEmails(t *testing.T, address string) int {
	t.Helper()

	count := 0
	for _, spelling := range []string{address, strings.ToUpper(address)} {
		count += len(w.emails(t, spelling, "registration.html")) + len(w.emails(t, spelling, "account-exists.html"))
	}

	return count
}

// TestSignUpPerAddressMailCap: sign-ups mail one address up to the daily cap,
// with or without an account, whatever the client IP and the per-IP limit.
func TestSignUpPerAddressMailCap(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		address  string
		template string
		perIP    int
	}{
		"account":                     {takenAddress, "account-exists.html", 0},
		"no account":                  {pendingAddress, "registration.html", 0},
		"account, per-IP limit on":    {takenAddress, "account-exists.html", 10},
		"no account, per-IP limit on": {pendingAddress, "registration.html", 10},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			w := newPendingWorld(t)
			w.account(t, takenAddress)
			w.svc.fullCfg.Auth.RegistrationMaxPendingPerIP = tc.perIP

			want := w.signUp(t, tc.address, "198.51.100.1:4000")
			r.Equal(http.StatusOK, want.status)

			// Each from its own network, so only the address is limited.
			for i := 2; i <= signUpMailMaxPerDay+3; i++ {
				got := w.signUp(t, tc.address, fmt.Sprintf("198.51.100.%d:4000", i))
				r.Equal(want, got, "sign-up %d", i)
				r.Len(w.emails(t, tc.address, tc.template), min(i, signUpMailMaxPerDay), "sign-up %d", i)
			}

			r.Equal(signUpMailMaxPerDay, w.signUpEmails(t, tc.address), "no other email either")

			day, err := w.db.GetStateEntry(w.ctx, nil, signUpMailDailyKeyPrefix+resendAddressHash(tc.address))
			r.NoError(err)
			r.WithinDuration(time.Now().Add(24*time.Hour), *day.ExpiresAt, time.Minute)
		})
	}
}

// TestSignUpMailCapSameClientIP: one network without a per-IP limit, the
// self-hosted default, is held by the cap alone.
func TestSignUpMailCapSameClientIP(t *testing.T) {
	t.Parallel()
	w := newPendingWorld(t)
	w.account(t, takenAddress)

	for range signUpMailMaxPerDay + 3 {
		w.signUp(t, takenAddress, limitTestIP+":4000")
		w.signUp(t, pendingAddress, limitTestIP+":4000")
	}

	require.Equal(t, signUpMailMaxPerDay, w.signUpEmails(t, takenAddress))
	require.Equal(t, signUpMailMaxPerDay, w.signUpEmails(t, pendingAddress))
}

func TestSignUpMailCapIgnoresCase(t *testing.T) {
	t.Parallel()

	for _, address := range []string{takenAddress, pendingAddress} {
		t.Run(address, func(t *testing.T) {
			t.Parallel()
			w := newPendingWorld(t)
			w.account(t, takenAddress)

			for range signUpMailMaxPerDay {
				w.signUp(t, address, limitTestIP+":4000")
				w.signUp(t, strings.ToUpper(address), limitTestIP+":4000")
			}

			require.Equal(t, signUpMailMaxPerDay, w.signUpEmails(t, address))
		})
	}
}

// TestSignUpOverTheMailCapIsNoOracle: over the cap, a free and a taken address
// answer the same as under it, then refuse the same sign-in.
func TestSignUpOverTheMailCapIsNoOracle(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)
	w.account(t, takenAddress)

	under := w.signUp(t, pendingAddress, limitTestIP+":4000")

	for range signUpMailMaxPerDay {
		w.signUp(t, pendingAddress, limitTestIP+":4000")
		w.signUp(t, takenAddress, limitTestIP+":4000")
	}

	for _, address := range []string{pendingAddress, takenAddress} {
		r.Equal(under, w.signUp(t, address, limitTestIP+":4000"), address)
		r.Equal(signUpMailMaxPerDay, w.signUpEmails(t, address), "precondition: over the cap")
		r.Equal(http.StatusForbidden, w.login(t, address, pendingPassword).Code, address)
	}

	// Another address has its own budget, and its link works.
	const other = "bob@acme.com"

	r.Equal(under, w.signUp(t, other, limitTestIP+":4000"))
	tokens := w.confirmTokens(t, other)
	r.Len(tokens, 1)

	_, err := w.svc.ConfirmRegistration(w.ctx, tokens[0])
	r.NoError(err)
	r.Equal(http.StatusOK, w.login(t, other, pendingPassword).Code)
}

// TestResendOverTheSignUpMailCap: someone whose sign-ups were used up by a
// third party still gets a link, for the last sign-up.
func TestResendOverTheSignUpMailCap(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	for range signUpMailMaxPerDay {
		w.signUp(t, pendingAddress, limitTestIP+":4000")
	}

	const lastPassword = "the-last-password"

	w.register(t, pendingAddress, lastPassword)

	known := w.confirmTokens(t, pendingAddress)
	r.Len(known, signUpMailMaxPerDay)

	w.resend(t, pendingAddress)
	r.Len(w.confirmTokens(t, pendingAddress), signUpMailMaxPerDay, "the sign-up started the cooldown")

	w.endCooldown(t, pendingAddress)
	w.resend(t, pendingAddress)

	_, err := w.svc.ConfirmRegistration(w.ctx, w.newToken(t, pendingAddress, known))
	r.NoError(err)
	r.Equal(http.StatusOK, w.login(t, pendingAddress, lastPassword).Code)
}

func TestSignUpMailCapEndsAfterItsWindow(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)
	w.account(t, takenAddress)

	for _, address := range []string{takenAddress, pendingAddress} {
		for range signUpMailMaxPerDay + 1 {
			w.signUp(t, address, limitTestIP+":4000")
		}

		r.Equal(signUpMailMaxPerDay, w.signUpEmails(t, address))

		w.setExpiry(t, signUpMailDailyKeyPrefix+resendAddressHash(address), time.Now().Add(-time.Minute))
		w.signUp(t, address, limitTestIP+":4000")
		r.Equal(signUpMailMaxPerDay+1, w.signUpEmails(t, address), address)
	}
}

// TestLinkSentBeforeKeysWereLowercased: a sign-up stored under the address as
// typed is still confirmed by its link.
func TestLinkSentBeforeKeysWereLowercased(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	w := newPendingWorld(t)

	const typed = "Alice@Acme.com"

	w.register(t, typed, pendingPassword)

	entry, err := w.db.GetStateEntry(w.ctx, nil, registrationKey(typed))
	r.NoError(err)
	r.Equal(typed, (*entry.Value)[keyEmail], "the address is kept as typed")

	ttl := time.Hour
	r.NoError(w.db.SetStateEntry(w.ctx, nil, registrationKeyPrefix+typed, entry.Value, &ttl))
	_, err = w.db.DeleteStateEntry(w.ctx, nil, registrationKey(typed))
	r.NoError(err)

	_, err = w.svc.ConfirmRegistration(w.ctx, w.confirmTokens(t, typed)[0])
	r.NoError(err)

	gone, err := w.db.GetStateEntry(w.ctx, nil, registrationKeyPrefix+typed)
	r.NoError(err)
	r.Nil(gone)
}

// TestResendStoreFailures: a failure after the answer sends nothing and is not
// visible; one on the per-IP counter is an error whatever the address.
func TestResendStoreFailures(t *testing.T) {
	t.Parallel()

	for name, fault := range map[string]sqlFault{
		"cooldown":    failingSQL(resendCooldownKeyPrefix),
		"daily":       failingSQL(resendDailyKeyPrefix),
		"pending":     failingSQL("SELECT", registrationKeyPrefix),
		"account":     failingSQL(`FROM "users"`),
		"token write": failingSQL(registrationTokenKeyPrefix),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := newPendingWorld(t)
			w.register(t, pendingAddress, pendingPassword)
			w.endCooldown(t, pendingAddress)

			installQueryFault(w.db).during(t, fault, func() {
				require.Equal(t, http.StatusOK, w.resend(t, pendingAddress).Code)
			})
			require.Len(t, w.confirmTokens(t, pendingAddress), 1)
		})
	}

	t.Run("per-IP counter", func(t *testing.T) {
		t.Parallel()

		w := newPendingWorld(t)
		installQueryFault(w.db).during(t, failingSQL("SELECT", resendIPKeyPrefix), func() {
			rec := postJSON(w.ctx, t, "/auth/resend-confirmation", `{"email":"alice@acme.com"}`, w.handler.ResendConfirmation)
			require.Equal(t, http.StatusInternalServerError, rec.Code)
		})
	})

	t.Run("sign-up counter", func(t *testing.T) {
		t.Parallel()

		w := newPendingWorld(t)
		installQueryFault(w.db).during(t, failingSQL(resendCooldownKeyPrefix), func() {
			_, err := w.svc.Register(w.ctx, RegisterRequest{Email: pendingAddress, Password: pendingPassword})
			require.ErrorContains(t, err, "failed to count the registration email")
		})
		require.Empty(t, w.confirmTokens(t, pendingAddress))
	})

	t.Run("sign-up daily counter", func(t *testing.T) {
		t.Parallel()

		w := newPendingWorld(t)
		installQueryFault(w.db).during(t, failingSQL(signUpMailDailyKeyPrefix), func() {
			_, err := w.svc.Register(w.ctx, RegisterRequest{Email: pendingAddress, Password: pendingPassword})
			require.ErrorContains(t, err, "failed to count the sign-ups of the address")
		})
		requireNothingSent(t, w.db, pendingAddress)
	})
}
