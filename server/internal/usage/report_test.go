package usage_test

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/usage"
)

const marker = "ZZ-LEAK-MARKER"

func stubHost(context.Context) usage.Host {
	return usage.Host{OS: "linux", Arch: "amd64", CPUs: 4}
}

func build(t *testing.T, svcDeps usage.Deps) *usage.Report {
	t.Helper()

	svcDeps.Now = func() time.Time { return fixedNow() }
	svcDeps.HostFn = stubHost

	report, err := usage.Build(t.Context(), svcDeps)
	require.NoError(t, err)

	return report
}

// leaksMarker reports whether the JSON of payload contains the marker.
func leaksMarker(t *testing.T, payload any) bool {
	t.Helper()

	return strings.Contains(strings.ToLower(mustJSON(t, payload)), strings.ToLower(marker))
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()

	raw, err := json.Marshal(v)
	require.NoError(t, err)

	return string(raw)
}

//nolint:paralleltest // sets the process-wide version
func TestBuildCountsAndSoftDeletes(t *testing.T) {
	setVersion(t, "1.2.3")

	ctx := t.Context()
	svc := newDB(t)

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, svc.CreateOrganization(ctx, org))

	gone := models.NewOrganization("gone", "Gone")
	require.NoError(t, svc.CreateOrganization(ctx, gone))
	require.NoError(t, svc.DeleteOrganization(ctx, gone.UID))

	user := models.NewUser("a@acme.test")
	require.NoError(t, svc.CreateUser(ctx, user))

	deletedUser := models.NewUser("b@acme.test")
	require.NoError(t, svc.CreateUser(ctx, deletedUser))
	require.NoError(t, svc.DeleteUser(ctx, deletedUser.UID))

	for i, typ := range []string{"http", "http", "tcp", "plugin-mine"} {
		check := models.NewCheck(org.UID, "c-"+strconv.Itoa(i), typ)
		require.NoError(t, svc.CreateCheck(ctx, check))
	}

	workerCheck := models.NewCheck(org.UID, "int-checks-w1", "checkworker")
	workerCheck.Internal = true
	require.NoError(t, svc.CreateCheck(ctx, workerCheck))

	jobsCheck := models.NewCheck(org.UID, "int-jobs-w1", "jobworker")
	jobsCheck.Internal = true
	require.NoError(t, svc.CreateCheck(ctx, jobsCheck))

	deadCheck := models.NewCheck(org.UID, "dead", "http")
	require.NoError(t, svc.CreateCheck(ctx, deadCheck))
	require.NoError(t, svc.DeleteCheck(ctx, deadCheck.UID))

	slack := models.NewIntegration(org.UID, models.ConnectionTypeSlack, "s")
	require.NoError(t, svc.CreateChannel(ctx, slack))

	custom := models.NewIntegration(org.UID, models.ConnectionType("secret-"+marker), "x")
	require.NoError(t, svc.CreateChannel(ctx, custom))

	page := models.NewStatusPage(org.UID, "Status", "status")
	require.NoError(t, svc.CreateStatusPage(ctx, page))

	deadPage := models.NewStatusPage(org.UID, "Dead", "dead")
	require.NoError(t, svc.CreateStatusPage(ctx, deadPage))
	require.NoError(t, svc.DeleteStatusPage(ctx, deadPage.UID))

	report := build(t, usage.Deps{DB: svc, Config: testConfig()})

	require.Equal(t, 1, report.Metrics.Orgs)
	require.Equal(t, 1, report.Metrics.Users)
	require.Equal(t, 1, report.Metrics.StatusPages)
	require.Equal(t, 4, report.Metrics.Checks)
	require.Equal(t, map[string]int{"http": 2, "tcp": 1, "other": 1}, report.Metrics.ChecksByType)
	require.Equal(t, map[string]int{"checkworker": 1, "jobworker": 1}, report.Metrics.InternalChecksByType)
	require.Equal(t, map[string]int{"seeded": 4}, report.Metrics.ChecksByOrigin)
	require.Equal(t, 4, report.Metrics.ChecksWithoutNotification)
	require.Equal(t, 2, report.Metrics.Integrations)
	require.Equal(t, map[string]int{"slack": 1, "other": 1}, report.Metrics.IntegrationsByType)

	require.Equal(t, "sqlite", report.Context.DBType)
	require.Equal(t, "self-hosted", report.Context.DeploymentMode)
	require.Equal(t, usage.SchemaVersion, report.SchemaVersion)
	require.Empty(t, report.InstallUID, "no identity yet: Build never creates one")

	require.Equal(t, map[string]int{"unset": 1}, report.Metrics.UsersByLanguage)
	require.Equal(t, 4, report.Metrics.ChecksEnabled)
	require.Equal(t, map[string]int{"le1m": 4}, report.Metrics.ChecksByPeriod)
	require.Equal(t, 4*1440, report.Metrics.CheckRunsPerDay)
	require.Len(t, report.Metrics.Features, 10)

	body := mustJSON(t, report)
	require.NotContains(t, body, "plugin-mine")
	require.NotContains(t, body, marker)
}

//nolint:paralleltest // sets the process-wide version
func TestBuildWithIdentity(t *testing.T) {
	setVersion(t, "1.2.3")

	svc := newDB(t)
	identity, err := usage.EnsureIdentity(t.Context(), svc, time.Now())
	require.NoError(t, err)

	report := build(t, usage.Deps{DB: svc, Config: testConfig()})
	require.Equal(t, identity.InstallUID, report.InstallUID)
	require.Equal(t, "1.2.3", report.Context.FirstVersion)
	require.NotNil(t, report.Context.FirstInstalledAt)
}

func TestBuildDBTypes(t *testing.T) {
	t.Parallel()

	for configured, want := range map[string]string{
		"postgres": "postgres", "postgres-embedded": "postgres", "sqlite": "sqlite", "": "sqlite", "weird": "other",
	} {
		cfg := testConfig()
		cfg.Database.Type = configured

		report := build(t, usage.Deps{DB: newDB(t), Config: cfg})
		require.Equal(t, want, report.Context.DBType, configured)
	}
}

// TestBuildNeverLeaksUserData seeds one of everything with a marker in every
// user-entered field and asserts the report never carries it.
//
//nolint:paralleltest // sets the process-wide version
func TestBuildNeverLeaksUserData(t *testing.T) {
	setVersion(t, "1.2.3")

	ctx := t.Context()
	svc := newDB(t)

	org := models.NewOrganization("org-"+marker, "Org "+marker)
	require.NoError(t, svc.CreateOrganization(ctx, org))

	user := models.NewUser("mail-" + marker + "@acme.test")
	user.Name = "User " + marker
	require.NoError(t, svc.CreateUser(ctx, user))

	name := "Check " + marker
	slug := "slug-" + marker
	desc := "desc " + marker
	check := models.NewCheck(org.UID, slug, "http")
	check.Name = &name
	check.Description = &desc
	check.Config = models.JSONMap{"url": "https://" + marker + ".example.test", "headers": marker}
	require.NoError(t, svc.CreateCheck(ctx, check))

	label, err := svc.GetOrCreateLabel(ctx, org.UID, "k-"+strings.ToLower(marker), "v-"+marker)
	require.NoError(t, err)
	require.NoError(t, svc.SetCheckLabels(ctx, check.UID, []string{label.UID}))

	integration := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "Integration "+marker)
	integration.Settings = models.JSONMap{"url": "https://" + marker + ".example.test"}
	require.NoError(t, svc.CreateChannel(ctx, integration))

	page := models.NewStatusPage(org.UID, "Page "+marker, "page-"+marker)
	require.NoError(t, svc.CreateStatusPage(ctx, page))

	_, err = usage.EnsureIdentity(ctx, svc, time.Now())
	require.NoError(t, err)

	report := build(t, usage.Deps{DB: svc, Config: testConfig()})
	require.Equal(t, 1, report.Metrics.Checks)
	require.False(t, leaksMarker(t, report))

	// Positive control: the same assertion, run on the seeded check row, must
	// see the marker.
	stored, err := svc.GetCheck(ctx, org.UID, check.UID)
	require.NoError(t, err)
	require.True(t, leaksMarker(t, stored), "the helper must see the marker in the seeded row")
}

func TestCollectHost(t *testing.T) {
	t.Parallel()

	host := usage.CollectHost(t.Context())
	require.NotEmpty(t, host.OS)
	require.NotEmpty(t, host.Arch)
	require.Positive(t, host.CPUs)
	require.Positive(t, host.MemoryUsedBytes)
}

func TestReportJSONShape(t *testing.T) {
	t.Parallel()

	for _, archive := range []bool{false, true} {
		cfg := testConfig()
		cfg.Archive.Enabled = archive

		report := build(t, usage.Deps{DB: newDB(t), Config: cfg})

		var root map[string]json.RawMessage
		require.NoError(t, json.Unmarshal([]byte(mustJSON(t, report)), &root))

		keys := make([]string, 0, len(root))
		for key := range root {
			keys = append(keys, key)
		}

		require.ElementsMatch(t,
			[]string{"schemaVersion", "date", "version", "context", "metrics"}, keys,
			"installUid is omitted while no identity exists")

		var metrics map[string]any
		require.NoError(t, json.Unmarshal(root["metrics"], &metrics))
		require.Equal(t, archive, metrics["archiveEnabled"])

		var ctxObj map[string]any
		require.NoError(t, json.Unmarshal(root["context"], &ctxObj))
		require.Equal(t, "linux", ctxObj["os"])
		require.Contains(t, ctxObj, "commit")
		require.NotContains(t, ctxObj, "version")
	}
}

func TestReportJSONRootKeysWithIdentity(t *testing.T) {
	t.Parallel()

	svc := newDB(t)
	_, err := usage.EnsureIdentity(t.Context(), svc, time.Now())
	require.NoError(t, err)

	report := build(t, usage.Deps{DB: svc, Config: testConfig()})

	var root map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(mustJSON(t, report)), &root))

	keys := make([]string, 0, len(root))
	for key := range root {
		keys = append(keys, key)
	}

	require.ElementsMatch(t, []string{"schemaVersion", "installUid", "date", "version", "context", "metrics"}, keys)
}

//nolint:paralleltest // sets the process-wide version
func TestBuildBucketsLanguagesAndProviders(t *testing.T) {
	setVersion(t, "1.2.3")

	ctx := t.Context()
	svc := newDB(t)

	for i, locale := range []string{"fr", "de", "tlh-" + marker, ""} {
		user := models.NewUser("u" + strconv.Itoa(i) + "@acme.com")
		require.NoError(t, svc.CreateUser(ctx, user))

		if locale != "" {
			require.NoError(t, svc.UpdateUser(ctx, user.UID,
				&models.UserUpdate{Preferences: &models.UserPreferences{Locale: locale}}))
		}

		if i == 0 {
			hash := "x"
			require.NoError(t, svc.UpdateUser(ctx, user.UID, &models.UserUpdate{PasswordHash: &hash}))
			require.NoError(t, svc.CreateUserProvider(ctx,
				models.NewUserProvider(user.UID, models.ProviderTypeGitHub, "gh-1")))
		}
	}

	report := build(t, usage.Deps{DB: svc, Config: testConfig()})

	require.Equal(t, map[string]int{"fr": 1, "de": 1, "other": 1, "unset": 1}, report.Metrics.UsersByLanguage)
	require.Equal(t, map[string]int{"password": 1, "github": 1}, report.Metrics.IdentitiesByProvider)
	require.NotContains(t, mustJSON(t, report), marker)
}

// TestBuildBucketsAgentReports keeps what an agent reported about itself
// (runtime, wrapper app, version) to known values.
//
//nolint:paralleltest // sets the process-wide version
func TestBuildBucketsAgentReports(t *testing.T) {
	setVersion(t, "1.2.3")

	ctx := t.Context()
	svc := newDB(t)
	now := time.Now() // the census reads the database against the real clock

	for i, agent := range []struct{ runtime, wrapper, version string }{
		{"docker", "", "1.2.3"},
		{"kubernetes", "android", "v1.2.3"},
		{"runtime-" + marker, "wrapper-" + marker, "9.9.9"},
		{"", "", ""},
	} {
		worker := models.NewWorker(models.AgentWorkerSlugPrefix+"agent"+strconv.Itoa(i), "agent")
		worker.LastActiveAt = &now
		worker.Capabilities = []string{models.CapabilityIPv6}

		if agent.runtime != "" {
			worker.AgentRuntime = &agent.runtime
		}

		if agent.version != "" {
			worker.Version = &agent.version
		}

		worker.AgentSystem = &models.AgentSystem{OS: "linux", Wrapper: models.AgentWrapper{Name: agent.wrapper}}
		require.NoError(t, svc.CreateWorker(ctx, worker))
	}

	report := build(t, usage.Deps{DB: svc, Config: testConfig()})
	agents := report.Metrics.Agents

	require.Equal(t, map[string]int{"docker": 1, "kubernetes": 1, "other": 1, "unknown": 1}, agents.ByRuntime24h)
	require.Equal(t, map[string]int{"none": 2, "android": 1, "other": 1}, agents.ByWrapper24h)
	require.Equal(t, map[string]int{"current": 2, "other": 1, "unknown": 1}, agents.ByVersion24h)
	require.Equal(t, map[string]int{"agent": 4}, report.Metrics.Workers.ByKind)
	require.Equal(t, map[string]int{"ipv6": 4}, report.Metrics.Workers.Capabilities24h)
	require.NotContains(t, mustJSON(t, report), marker)
}
