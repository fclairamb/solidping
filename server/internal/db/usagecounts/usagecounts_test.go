package usagecounts_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/db/usagecounts"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

func TestQueryFailsOnBrokenDatabase(t *testing.T) {
	t.Parallel()

	for _, table := range []string{
		"status_pages", "organizations", "users", "checks", "integrations", "jobs",
		"user_providers", "workers", "agents", "incidents", "incident_notifications", "labels", "slos",
		"check_channels",
	} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()

			broken, openErr := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
			require.NoError(t, openErr)
			require.NoError(t, broken.Initialize(t.Context()))
			t.Cleanup(func() { _ = broken.Close() })

			_, execErr := broken.DB().ExecContext(t.Context(), "PRAGMA foreign_keys = OFF")
			require.NoError(t, execErr)
			_, execErr = broken.DB().ExecContext(t.Context(), "DROP TABLE "+table)
			require.NoError(t, execErr)

			var err error

			if table == "jobs" {
				_, err = usagecounts.NextPendingGlobalJobAt(t.Context(), broken.DB(), "usage")
			} else {
				_, err = usagecounts.Query(t.Context(), broken.DB())
			}

			require.Error(t, err)
		})
	}
}

func TestQueryCountsRows(t *testing.T) {
	t.Parallel()

	database, openErr := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, openErr)
	require.NoError(t, database.Initialize(t.Context()))
	t.Cleanup(func() { _ = database.Close() })

	empty, err := usagecounts.Query(t.Context(), database.DB())
	require.NoError(t, err)
	require.Nil(t, empty.OldestOrgCreatedAt)

	org := models.NewOrganization("acme", "Acme")
	require.NoError(t, database.CreateOrganization(t.Context(), org))
	require.NoError(t, database.CreateChannel(t.Context(),
		models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "hook")))

	counts, err := usagecounts.Query(t.Context(), database.DB())
	require.NoError(t, err)
	require.Equal(t, 1, counts.Orgs)
	require.Equal(t, 1, counts.Integrations)
	require.Equal(t, 1, counts.IntegrationsByType["webhook"])
	require.NotNil(t, counts.OldestOrgCreatedAt)
}

func TestQueryActivityAndFeatures(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	database, openErr := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(openErr)
	r.NoError(database.Initialize(ctx))
	t.Cleanup(func() { _ = database.Close() })

	now := time.Now().UTC()
	recent := now.Add(-2 * 24 * time.Hour)
	stale := now.Add(-20 * 24 * time.Hour)

	org := models.NewOrganization("acme", "Acme")
	r.NoError(database.CreateOrganization(ctx, org))

	// Users: one French and active this week, one unset and active this
	// month, one with a locale outside the list and never active.
	for _, u := range []struct {
		email  string
		locale string
		active *time.Time
	}{
		{"fr@acme.com", "fr", &recent},
		{"unset@acme.com", "", &stale},
		{"xx@acme.com", "xx", nil},
	} {
		user := models.NewUser(u.email)
		r.NoError(database.CreateUser(ctx, user))

		update := &models.UserUpdate{LastActiveAt: u.active}
		if u.locale != "" {
			update.Preferences = &models.UserPreferences{Locale: u.locale}
		}

		if update.LastActiveAt != nil || update.Preferences != nil {
			r.NoError(database.UpdateUser(ctx, user.UID, update))
		}

		if u.locale == "fr" {
			hash := "x"
			r.NoError(database.UpdateUser(ctx, user.UID, &models.UserUpdate{PasswordHash: &hash}))
			r.NoError(database.CreateUserProvider(ctx, models.NewUserProvider(user.UID, models.ProviderTypeGoogle, "g-1")))
		}
	}

	// Workers: two regions, one seen recently.
	for i, region := range []string{"eu", "us"} {
		worker := models.NewWorker("w-"+region, "W "+region)
		worker.Region = &region

		if i == 0 {
			worker.LastActiveAt = &now
		}

		r.NoError(database.CreateWorker(ctx, worker))
	}

	// The workers row of an agent, seen recently, that reported about itself.
	agentWorker := models.NewWorker(models.AgentWorkerSlugPrefix+"0123456789ab", "agent")
	agentWorker.LastActiveAt = &now
	agentWorker.Capabilities = []string{models.CapabilityIPv4, models.CapabilityICMP, "check-type-http"}
	agentVersion, agentRuntime := "1.2.3", "docker"
	agentWorker.Version = &agentVersion
	agentWorker.AgentRuntime = &agentRuntime
	agentWorker.AgentSystem = &models.AgentSystem{OS: "linux", Wrapper: models.AgentWrapper{Name: "android"}}
	r.NoError(database.CreateWorker(ctx, agentWorker))

	// Agents: one org agent seen recently, one revoked.
	seen := models.NewAgent(org.UID, "home", "a1", "pub1", "seal1", "fp1")
	seen.LastSeenAt = &now
	revoked := models.NewAgent(org.UID, "home", "a2", "pub2", "seal2", "fp2")
	revoked.Status = models.AgentStatusRevoked

	for _, agent := range []*models.Agent{seen, revoked} {
		_, err := database.DB().NewInsert().Model(agent).Exec(ctx)
		r.NoError(err)
	}

	// Checks: a 30s check in 2 regions, a 1m check, a disabled 10m check.
	fast := models.NewCheck(org.UID, "fast", "http")
	fast.Period = timeutils.Duration(30 * time.Second)
	fast.Regions = []string{"eu", "us"}
	r.NoError(database.CreateCheck(ctx, fast))

	r.NoError(database.CreateCheck(ctx, models.NewCheck(org.UID, "minute", "http")))

	slow := models.NewCheck(org.UID, "slow", "http")
	slow.Period = timeutils.Duration(10 * time.Minute)
	slow.Enabled = false
	r.NoError(database.CreateCheck(ctx, slow))

	// The internal check of a worker process: counted apart, never as a check.
	internal := models.NewCheck(org.UID, "int-checks-w-eu", "checkworker")
	internal.Internal = true
	internal.Enabled = false
	r.NoError(database.CreateCheck(ctx, internal))

	// The 1m check was created by a user and notifies through an integration;
	// the 30s one notifies nobody.
	creator := "user-uid"
	_, err := database.DB().NewUpdate().Model((*models.Check)(nil)).
		Set("created_by = ?", creator).Set("status = ?", models.CheckStatusUp).
		Where("slug = ?", "minute").Exec(ctx)
	r.NoError(err)

	minute, err := database.GetCheckByUidOrSlug(ctx, org.UID, "minute")
	r.NoError(err)

	hook := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "hook")
	r.NoError(database.CreateChannel(ctx, hook))
	r.NoError(database.CreateCheckConnection(ctx, models.NewCheckConnection(minute.UID, hook.UID, org.UID)))

	// Incidents: one this week, one older.
	incident := models.NewIncident(org.UID, fast.UID, recent, "down")
	r.NoError(database.CreateIncident(ctx, incident))
	r.NoError(database.CreateIncident(ctx, models.NewIncident(org.UID, fast.UID, stale, "old")))

	users, err := database.ListUsers(ctx)
	r.NoError(err)

	sent := models.NewIncidentNotificationForUser(
		org.UID, incident.UID, "opened", "escalation", users[0].UID, "email", nil, nil)
	sent.Status = models.IncidentNotificationStatusSent
	sent.SentAt = &recent
	r.NoError(database.CreateIncidentNotification(ctx, sent))

	failed := models.NewIncidentNotificationForUser(
		org.UID, incident.UID, "opened", "escalation", users[0].UID, "email", nil, nil)
	failed.Status = models.IncidentNotificationStatusFailed
	r.NoError(database.CreateIncidentNotification(ctx, failed))

	r.NoError(database.CreateCheckGroup(ctx, models.NewCheckGroup(org.UID, "Group", "group")))

	overdue := models.NewJob(nil, "usage")
	overdue.ScheduledAt = now.Add(-time.Hour)
	r.NoError(database.CreateJob(ctx, overdue))

	counts, err := usagecounts.QueryAt(ctx, database.DB(), now)
	r.NoError(err)

	r.Equal(map[string]int{"fr": 1, "": 1, "xx": 1}, counts.UsersByLocale)
	r.Equal(1, counts.ActiveUsers7d)
	r.Equal(2, counts.ActiveUsers30d)
	r.Equal(1, counts.UsersWithPassword)
	r.Equal(map[string]int{"google": 1}, counts.IdentitiesByProvider)

	r.Equal(3, counts.Workers)
	r.Equal(2, counts.WorkersActive24h)
	r.Equal(2, counts.WorkerRegions)
	r.Equal(map[string]int{models.WorkerKindServer: 2, models.WorkerKindAgent: 1}, counts.WorkersByKind)
	r.Equal(1, counts.WorkersStale7d)
	r.Equal(map[string]int{models.CapabilityIPv4: 1, models.CapabilityICMP: 1}, counts.WorkerCapabilities24h)
	r.Equal(map[string]int{"docker": 1}, counts.AgentsByRuntime24h)
	r.Equal(map[string]int{"android": 1}, counts.AgentsByWrapper24h)
	r.Equal(map[string]int{"1.2.3": 1}, counts.AgentsByVersion24h)

	r.Equal(map[string]int{models.AgentKindOrg: 2}, counts.AgentsByKind)
	r.Equal(map[string]int{models.AgentStatusActive: 1, models.AgentStatusRevoked: 1}, counts.AgentsByStatus)
	r.Equal(1, counts.AgentsSeen24h)

	r.Equal(2, counts.ChecksEnabled)
	r.Equal(map[string]int{
		models.CheckPeriodBucket30s: 1, models.CheckPeriodBucket1m: 1, models.CheckPeriodBucketLonger: 1,
	}, counts.ChecksByPeriod)
	r.Equal(1, counts.MultiRegionChecks)
	r.Equal(2880*2+1440, counts.CheckRunsPerDay)

	r.Equal(3, counts.Checks)
	r.Equal(map[string]int{"http": 3}, counts.ChecksByType)
	r.Equal(map[string]int{"checkworker": 1}, counts.InternalChecksByType)
	r.Equal(map[string]int{"up": 1, "created": 2}, counts.ChecksByStatus)
	r.Equal(map[string]int{models.PlacementPinned: 3}, counts.ChecksByPlacement)
	r.Equal(map[string]int{models.CheckOriginUser: 1, models.CheckOriginSeeded: 2}, counts.ChecksByOrigin)
	r.Equal(1, counts.ChecksWithoutNotification, "the 30s check: the 1m one has an integration, the 10m one is off")
	r.Equal(map[string]int{"email": 1}, counts.NotificationsFailed7dByType)

	r.Equal(1, counts.Incidents7d)
	r.Equal(map[string]int{"email": 1}, counts.NotificationsSent7dByType)

	r.Equal(1, counts.Features[models.UsageFeatureCheckGroups])
	r.Equal(0, counts.Features[models.UsageFeatureSLOs])
	r.GreaterOrEqual(counts.OverdueJobs, 1)
}
