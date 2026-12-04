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

	require.Equal(t, 1, report.Counts.Orgs)
	require.Equal(t, 1, report.Counts.Users)
	require.Equal(t, 1, report.Counts.StatusPages)
	require.Equal(t, 4, report.Counts.Checks)
	require.Equal(t, map[string]int{"http": 2, "tcp": 1, "other": 1}, report.Counts.ChecksByType)
	require.Equal(t, 2, report.Counts.Integrations)
	require.Equal(t, map[string]int{"slack": 1, "other": 1}, report.Counts.IntegrationsByType)

	require.Equal(t, "sqlite", report.Core.DBType)
	require.Equal(t, "self-hosted", report.Core.DeploymentMode)
	require.Equal(t, usage.SchemaVersion, report.Schema)
	require.Empty(t, report.InstallUID, "no identity yet: Build never creates one")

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
	require.Equal(t, "1.2.3", report.Core.FirstVersion)
	require.NotNil(t, report.Core.FirstInstalledAt)
}

func TestBuildDBTypes(t *testing.T) {
	t.Parallel()

	for configured, want := range map[string]string{
		"postgres": "postgres", "postgres-embedded": "postgres", "sqlite": "sqlite", "": "sqlite", "weird": "other",
	} {
		cfg := testConfig()
		cfg.Database.Type = configured

		report := build(t, usage.Deps{DB: newDB(t), Config: cfg})
		require.Equal(t, want, report.Core.DBType, configured)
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
	require.Equal(t, 1, report.Counts.Checks)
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
