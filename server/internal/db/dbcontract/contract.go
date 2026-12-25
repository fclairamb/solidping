// Package dbcontract holds behavior tests that every db.Service dialect must
// pass identically. Each dialect's test package calls Run with its own
// service, so a query that SQLite accepts and Postgres refuses (or the
// reverse) fails in exactly one place. It is a plain (non-_test) package only
// because Go cannot import a _test file across packages; nothing in the server
// links it.
package dbcontract

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// fixture is the org, user and check every group of the contract builds on.
type fixture struct {
	svc   db.Service
	org   *models.Organization
	user  *models.User
	check *models.Check
}

func newFixture(t *testing.T, svc db.Service) *fixture {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)

	org := models.NewOrganization("contract-org", "Contract Org")
	must.NoError(svc.CreateOrganization(ctx, org))

	user := models.NewUser("contract@acme.com")
	must.NoError(svc.CreateUser(ctx, user))

	check := models.NewCheck(org.UID, "contract-check", "http")
	must.NoError(svc.CreateCheck(ctx, check))

	return &fixture{svc: svc, org: org, user: user, check: check}
}

// Run executes every contract group against svc, which must be freshly
// initialized and empty.
func Run(t *testing.T, svc db.Service) {
	t.Helper()

	fix := newFixture(t, svc)

	groups := []struct {
		name string
		run  func(*testing.T, *fixture)
	}{
		{"organization_slugs_and_membership", runOrganizations},
		{"severities", runSeverities},
		{"check_groups", runCheckGroups},
		{"nested_check_groups", runNestedCheckGroups},
		{"teams", runTeams},
		{"maintenance_windows", runMaintenanceWindows},
		{"slos", runSLOs},
		{"report_schedules", runReportSchedules},
		{"escalation_policies", runEscalation},
		{"on_call", runOnCall},
		{"org_event_feeds", runOrgEventFeeds},
		{"check_dependencies", runCheckDependencies},
		{"providers", runProviders},
		{"user_tokens", runUserTokens},
		{"passkeys", runPasskeys},
		{"system_parameters", runSystemParameters},
		{"super_admin_source", runSuperAdminSource},
		{"member_role_source", runMemberRoleSource},
		{"entitlements", runEntitlements},
		{"status_pages", runStatusPages},
		{"status_page_aggregates", runStatusPageAggregates},
		{"status_page_aggregate_targets", runStatusPageAggregateTargets},
		{"check_connections", runCheckConnections},
		{"coverage_queries", runCoverageQueries},
		{"incident_members", runIncidentMembers},
		{"open_incident_flags", runOpenIncidentFlags},
		{"incident_targets", runIncidentTargets},
		{"events_and_labels", runEventsAndLabels},
		{"audit_retention", runAuditRetention},
		{"bulk_results", runBulkResults},
		{"label_counts_scoped_to_selection", runLabelCountsScopedToSelection},
		{"status_filter_disabled", runStatusFilterDisabled},
		{"check_disabled_at", runCheckDisabledAt},
		{"access_review_batch_reads", runAccessReviewBatchReads},
		{"agents", runAgents},
		{"event_actor_agent", runEventActorAgent},
		{"user_contacts", runUserContacts},
		{"member_removal_contacts", runMemberRemovalContacts},
		{"incident_notifications", runIncidentNotifications},
		{"publications_and_status_updates", runPublicationsAndStatusUpdates},
		{"publication_impacts", runPublicationImpacts},
		{"check_updates_and_filters", runCheckUpdatesAndFilters},
		{"slo_and_status_page_updates", runSLOAndStatusPageUpdates},
		{"state_entries", runStateEntries},
		{"update_every_field", runUpdateEveryField},
		{"enabled_checks_by_type", runEnabledChecksByType},
		{"history_reset", runHistoryReset},
		{"check_samples", runCheckSamples},
		{"check_stats_filters", runCheckStatsFilters},
		{"recent_failures", runRecentFailures},
		{"audit_streams", runAuditStreams},
		{"system_audit_streams", runSystemAuditStreams},
		{"member_by_invalid_uid", runMemberByInvalidUID},
	}

	for _, g := range groups {
		t.Run(g.name, func(t *testing.T) { g.run(t, fix) })
	}
}
