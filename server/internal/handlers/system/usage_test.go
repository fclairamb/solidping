package system_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	authpkg "github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/handlers/system"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/middleware"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/usage"
	"github.com/fclairamb/solidping/server/internal/version"
)

type usageSetup struct {
	dbSvc      *sqlite.Service
	cfg        *config.Config
	server     *httptest.Server
	superToken string
	adminToken string
}

func newUsageSetup(t *testing.T, optOut bool) *usageSetup {
	t.Helper()

	previous := version.Version
	version.Version = "1.2.3"

	t.Cleanup(func() { version.Version = previous })

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	authCfg := config.AuthConfig{
		Keys:               signingkeys.Static([]byte("system-usage-test-secret")),
		AccessTokenExpiry:  time.Hour,
		RefreshTokenExpiry: 7 * 24 * time.Hour,
	}
	cfg := &config.Config{
		Auth:       authCfg,
		Deployment: config.DeploymentConfig{Mode: config.DeploymentModeSelfHosted},
		Usage:      config.UsageConfig{URL: config.DefaultUsageURL, Disabled: optOut},
	}
	authService := authpkg.NewService(dbSvc, authCfg, cfg, nil, nil)
	authMW := middleware.NewAuthMiddleware(authService, dbSvc, cfg)

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	mkUser := func(email string, superAdmin bool) string {
		user := models.NewUser(email)
		pwd := "$plaintext$pw"
		user.PasswordHash = &pwd
		user.SuperAdmin = superAdmin
		r.NoError(dbSvc.CreateUser(ctx, user))
		r.NoError(dbSvc.CreateOrganizationMember(
			ctx, models.NewOrganizationMember(org.UID, user.UID, models.MemberRoleAdmin)))

		login, loginErr := authService.Login(ctx, org.Slug, email, "pw", authpkg.Context{})
		r.NoError(loginErr)

		return login.AccessToken
	}

	setup := &usageSetup{
		dbSvc:      dbSvc,
		cfg:        cfg,
		superToken: mkUser("super@acme.com", true),
		adminToken: mkUser("admin@acme.com", false),
	}

	handler := system.NewHandler(system.NewService(dbSvc), cfg)
	router := httpx.New()
	group := router.NewGroup("/api/v1/system").
		Use(authMW.RequireAuth).
		Use(authMW.RequireSuperAdmin)
	group.GET("/usage", handler.GetUsage)

	setup.server = httptest.NewServer(router)
	t.Cleanup(setup.server.Close)

	return setup
}

func (s *usageSetup) get(t *testing.T, token string) (int, []byte) {
	t.Helper()

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, s.server.URL+"/api/v1/system/usage", nil)
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)

	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)

	return resp.StatusCode, raw
}

//nolint:paralleltest // sets the process-wide version
func TestGetUsage(t *testing.T) {
	setup := newUsageSetup(t, false)
	ctx := t.Context()

	code, _ := setup.get(t, setup.adminToken)
	require.Equal(t, http.StatusForbidden, code)

	identity, err := usage.EnsureIdentity(ctx, setup.dbSvc, time.Now())
	require.NoError(t, err)

	jobs := jobsvc.NewService(setup.dbSvc.DB(), setup.dbSvc, notifier.NewLocalEventNotifier(), nil)
	at := time.Now().Add(12 * time.Hour).UTC().Truncate(time.Second)
	_, err = jobs.CreateJob(ctx, "", string(jobdef.JobTypeUsage), nil, &jobsvc.JobOptions{ScheduledAt: &at})
	require.NoError(t, err)

	require.NoError(t, setup.dbSvc.SetAppSettings(ctx, map[string]string{
		usage.KeyLastSentAt: "2026-12-04T10:00:00Z", usage.KeyLastStatus: "ok",
	}))

	code, body := setup.get(t, setup.superToken)
	require.Equal(t, http.StatusOK, code, string(body))

	var resp system.UsageResponse
	require.NoError(t, json.Unmarshal(body, &resp))
	require.True(t, resp.Enabled)
	require.Empty(t, resp.DisabledReason)
	require.Equal(t, config.DefaultUsageURL, resp.Endpoint)
	require.Equal(t, "SP_I_USE_BUT_DONT_WANT_TO_HELP", resp.OptOutEnvVar)
	require.Equal(t, "ok", resp.LastStatus)
	require.NotNil(t, resp.LastSentAt)
	require.NotNil(t, resp.NextPingAt)
	require.WithinDuration(t, at, *resp.NextPingAt, time.Second)

	want, err := usage.Build(ctx, usage.Deps{DB: setup.dbSvc, Config: setup.cfg})
	require.NoError(t, err)
	require.Equal(t, identity.InstallUID, resp.Payload.InstallUID)
	// The uptime is read from the clock at each build: the second build can
	// land one second later. Bound it, then compare the rest exactly.
	require.InDelta(t, want.Metrics.ProcessUptimeSeconds, resp.Payload.Metrics.ProcessUptimeSeconds, 1)
	want.Metrics.ProcessUptimeSeconds = resp.Payload.Metrics.ProcessUptimeSeconds
	require.Equal(t, want.Metrics, resp.Payload.Metrics)
	want.Context.Host, resp.Payload.Context.Host = usage.Host{}, usage.Host{} // host facts vary between builds
	require.Equal(t, want.Version, resp.Payload.Version)
	require.Equal(t, want.Context, resp.Payload.Context)
}

//nolint:paralleltest // sets the process-wide version
func TestGetUsageDisabledWritesNothing(t *testing.T) {
	setup := newUsageSetup(t, true)

	code, body := setup.get(t, setup.superToken)
	require.Equal(t, http.StatusOK, code, string(body))

	var resp system.UsageResponse
	require.NoError(t, json.Unmarshal(body, &resp))
	require.False(t, resp.Enabled)
	require.Equal(t, usage.ReasonOptOut, resp.DisabledReason)
	require.NotNil(t, resp.Payload)
	require.Empty(t, resp.Payload.InstallUID)
	require.Nil(t, resp.NextPingAt)

	n, err := setup.dbSvc.DB().NewSelect().TableExpr("app_settings").
		Where("key LIKE 'usage.%'").Count(t.Context())
	require.NoError(t, err)
	require.Zero(t, n, "the endpoint never creates the identity")
}

//nolint:paralleltest // sets the process-wide version
func TestGetUsageStoreFailure(t *testing.T) {
	setup := newUsageSetup(t, false)

	_, err := setup.dbSvc.DB().ExecContext(t.Context(), "DROP TABLE app_settings")
	require.NoError(t, err)

	code, _ := setup.get(t, setup.superToken)
	require.Equal(t, http.StatusInternalServerError, code)
}
