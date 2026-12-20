package onboarding

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

type fixture struct {
	t   *testing.T
	ctx context.Context //nolint:containedctx // test fixture: one background context per test
	db  *sqlite.Service
	org *models.Organization
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	r := require.New(t)
	ctx := context.Background()

	dbService, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = dbService.Close() })
	r.NoError(dbService.Initialize(ctx))

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbService.CreateOrganization(ctx, org))

	f := &fixture{t: t, ctx: ctx, db: dbService, org: org}
	f.addMember("owner@acme.com")

	return f
}

func (f *fixture) addMember(email string) {
	r := require.New(f.t)
	user := models.NewUser(email)
	r.NoError(f.db.CreateUser(f.ctx, user))

	now := time.Now()
	member := models.NewOrganizationMember(f.org.UID, user.UID, models.MemberRoleOwner)
	member.JoinedAt = &now
	r.NoError(f.db.CreateOrganizationMember(f.ctx, member))
}

func (f *fixture) addCheck(slug string, internal bool) {
	check := models.NewCheck(f.org.UID, slug, "http")
	check.Internal = internal
	require.NoError(f.t, f.db.CreateCheck(f.ctx, check))
}

// addSample seeds a check marked as a first-boot sample (spec 2026-12-16-21).
func (f *fixture) addSample(slug string) *models.Check {
	check := models.NewCheck(f.org.UID, slug, "http")
	state := models.SampleStatePending
	check.SampleState = &state
	require.NoError(f.t, f.db.CreateCheck(f.ctx, check))

	return check
}

// keepSample clears the sample marker, as PATCH with sample: false does.
func (f *fixture) keepSample(check *models.Check) {
	require.NoError(f.t, f.db.UpdateCheck(f.ctx, check.UID, &models.CheckUpdate{ClearSampleState: true}))
}

func (f *fixture) addIntegration(connType models.ConnectionType, enabled bool) {
	integration := models.NewIntegration(f.org.UID, connType, string(connType))
	integration.Enabled = enabled
	require.NoError(f.t, f.db.CreateChannel(f.ctx, integration))
}

func (f *fixture) addReportSchedule(enabled bool) {
	schedule := models.NewReportSchedule(f.org.UID, "Weekly", models.ReportFrequencyMonthly)
	schedule.Enabled = enabled
	require.NoError(f.t, f.db.CreateReportSchedule(f.ctx, schedule))
}

func (f *fixture) addInvitation(name string, ttl time.Duration) {
	value := models.JSONMap{"email": name + "@acme.com", "role": "user"}
	require.NoError(f.t, f.db.SetStateEntry(f.ctx, &f.org.UID, models.InviteStateKeyPrefix+name, &value, &ttl))
}

func (f *fixture) step(asAdmin bool, id string) bool {
	f.t.Helper()
	r := require.New(f.t)

	progress, err := NewService(f.db).GetProgress(f.ctx, f.org.Slug, asAdmin)
	r.NoError(err)
	r.Len(progress.Steps, progress.TotalCount)

	done := 0
	for _, s := range progress.Steps {
		if s.Done {
			done++
		}
	}
	r.Equal(done, progress.DoneCount)

	for _, s := range progress.Steps {
		if s.ID == id {
			return s.Done
		}
	}

	r.Failf("step not found", "step %q is missing", id)

	return false
}

func TestStepsInDisplayOrder(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	f := newFixture(t)

	progress, err := NewService(f.db).GetProgress(f.ctx, f.org.Slug, true)
	r.NoError(err)

	ids := make([]string, 0, len(progress.Steps))
	for _, s := range progress.Steps {
		ids = append(ids, s.ID)
	}

	r.Equal([]string{StepCheck, StepAlerts, StepReport, StepStatusPage, StepTeam}, ids)
	r.Equal(5, progress.TotalCount)
	r.Equal(0, progress.DoneCount)
}

func TestProgressRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		setup   func(f *fixture)
		asAdmin bool
		step    string
		want    bool
	}{
		{"no check", func(*fixture) {}, true, StepCheck, false},
		{"one check", func(f *fixture) { f.addCheck("web", false) }, true, StepCheck, true},
		{"only an internal check", func(f *fixture) { f.addCheck("internal", true) }, true, StepCheck, false},
		{
			"only samples",
			func(f *fixture) { f.addSample("sample-a"); f.addSample("sample-b") }, true, StepCheck, false,
		},
		{
			"samples plus a created check",
			func(f *fixture) { f.addSample("sample-a"); f.addCheck("web", false) }, true, StepCheck, true,
		},
		{
			"only samples, one kept",
			func(f *fixture) { f.addSample("sample-a"); f.keepSample(f.addSample("sample-b")) }, true, StepCheck, true,
		},
		{
			"unmarked seeded checks, as in test and demo modes",
			func(f *fixture) { f.addCheck("seeded-a", false); f.addCheck("seeded-b", false) }, true, StepCheck, true,
		},
		{"no integration", func(*fixture) {}, true, StepAlerts, false},
		{
			"disabled notifiable integration",
			func(f *fixture) { f.addIntegration(models.ConnectionTypeEmail, false) }, true, StepAlerts, false,
		},
		{
			"enabled data source only",
			func(f *fixture) { f.addIntegration(models.ConnectionTypeFreebox, true) }, true, StepAlerts, false,
		},
		{
			"enabled notifiable integration",
			func(f *fixture) { f.addIntegration(models.ConnectionTypeSlack, true) }, true, StepAlerts, true,
		},
		{"no report schedule", func(*fixture) {}, true, StepReport, false},
		{"disabled report schedule", func(f *fixture) { f.addReportSchedule(false) }, true, StepReport, false},
		{"enabled report schedule", func(f *fixture) { f.addReportSchedule(true) }, true, StepReport, true},
		{"no status page", func(*fixture) {}, true, StepStatusPage, false},
		{
			"a status page",
			func(f *fixture) {
				require.NoError(f.t, f.db.CreateStatusPage(f.ctx, models.NewStatusPage(f.org.UID, "Status", "status")))
			},
			true, StepStatusPage, true,
		},
		{"a single member", func(*fixture) {}, true, StepTeam, false},
		{"two members", func(f *fixture) { f.addMember("second@acme.com") }, false, StepTeam, true},
		{
			"one member and a pending invitation, as admin",
			func(f *fixture) { f.addInvitation("pending", time.Hour) }, true, StepTeam, true,
		},
		{
			"one member and a pending invitation, as a plain member",
			func(f *fixture) { f.addInvitation("pending", time.Hour) }, false, StepTeam, false,
		},
		{
			"one member and an expired invitation",
			func(f *fixture) { f.addInvitation("expired", -time.Hour) }, true, StepTeam, false,
		},
		{
			"one member and an invitation entry without value",
			func(f *fixture) {
				require.NoError(f.t, f.db.SetStateEntry(f.ctx, &f.org.UID, models.InviteStateKeyPrefix+"novalue", nil, nil))
			},
			true, StepTeam, false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t)
			tt.setup(f)
			require.Equal(t, tt.want, f.step(tt.asAdmin, tt.step))
		})
	}
}

func TestUnknownOrganization(t *testing.T) {
	t.Parallel()
	f := newFixture(t)

	_, err := NewService(f.db).GetProgress(f.ctx, "nope", true)
	require.ErrorIs(t, err, ErrOrganizationNotFound)
}

// failingStore wraps the real store and fails the call named by failOn.
type failingStore struct {
	Store
	failOn string
}

var errBoom = errors.New("boom")

func (s *failingStore) GetCheckStatusCounts(
	ctx context.Context, orgUID string, filter *models.ListChecksFilter,
) ([]models.CheckStatusCount, error) {
	if s.failOn == "checks" {
		return nil, errBoom
	}

	return s.Store.GetCheckStatusCounts(ctx, orgUID, filter)
}

func (s *failingStore) ListChannels(
	ctx context.Context, filter *models.ListIntegrationsFilter,
) ([]*models.Integration, error) {
	if s.failOn == "channels" {
		return nil, errBoom
	}

	return s.Store.ListChannels(ctx, filter)
}

func (s *failingStore) ListReportSchedules(ctx context.Context, orgUID string) ([]*models.ReportSchedule, error) {
	if s.failOn == "reports" {
		return nil, errBoom
	}

	return s.Store.ListReportSchedules(ctx, orgUID)
}

func (s *failingStore) ListStatusPages(ctx context.Context, orgUID string) ([]*models.StatusPage, error) {
	if s.failOn == "pages" {
		return nil, errBoom
	}

	return s.Store.ListStatusPages(ctx, orgUID)
}

func (s *failingStore) CountMembersForOrg(ctx context.Context, orgUID string) (int, error) {
	if s.failOn == "members" {
		return 0, errBoom
	}

	return s.Store.CountMembersForOrg(ctx, orgUID)
}

func (s *failingStore) ListStateEntries(
	ctx context.Context, orgUID *string, keyPrefix string,
) ([]*models.StateEntry, error) {
	if s.failOn == "invitations" {
		return nil, errBoom
	}

	return s.Store.ListStateEntries(ctx, orgUID, keyPrefix)
}

func TestStoreErrorsPropagate(t *testing.T) {
	t.Parallel()

	for _, failOn := range []string{"checks", "channels", "reports", "pages", "members", "invitations"} {
		t.Run(failOn, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t)

			_, err := NewService(&failingStore{Store: f.db, failOn: failOn}).GetProgress(f.ctx, f.org.Slug, true)
			require.ErrorIs(t, err, errBoom)
		})
	}
}
