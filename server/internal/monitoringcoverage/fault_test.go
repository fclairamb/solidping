package monitoringcoverage_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/monitoringcoverage"
)

var errInjected = errors.New("injected database failure")

// faultyDB delegates to a real database and fails the call it is told to.
type faultyDB struct {
	db.Service

	fail string
}

func (f *faultyDB) err(name string) error {
	if f.fail == name {
		return errInjected
	}

	return nil
}

func (f *faultyDB) ListEscalationPolicies(ctx context.Context, orgUID string) ([]*models.EscalationPolicy, error) {
	if err := f.err("ListEscalationPolicies"); err != nil {
		return nil, err
	}

	return f.Service.ListEscalationPolicies(ctx, orgUID)
}

func (f *faultyDB) GetOrganization(ctx context.Context, uid string) (*models.Organization, error) {
	if err := f.err("GetOrganization"); err != nil {
		return nil, err
	}

	return f.Service.GetOrganization(ctx, uid)
}

func (f *faultyDB) ListEscalationPolicySteps(ctx context.Context, uid string) ([]*models.EscalationPolicyStep, error) {
	if err := f.err("ListEscalationPolicySteps"); err != nil {
		return nil, err
	}

	return f.Service.ListEscalationPolicySteps(ctx, uid)
}

func (f *faultyDB) ListEscalationPolicyTargets(
	ctx context.Context, stepUIDs []string,
) ([]*models.EscalationPolicyTarget, error) {
	if err := f.err("ListEscalationPolicyTargets"); err != nil {
		return nil, err
	}

	return f.Service.ListEscalationPolicyTargets(ctx, stepUIDs)
}

func (f *faultyDB) ListOnCallScheduleUsers(ctx context.Context, uid string) ([]*models.OnCallScheduleUser, error) {
	if err := f.err("ListOnCallScheduleUsers"); err != nil {
		return nil, err
	}

	return f.Service.ListOnCallScheduleUsers(ctx, uid)
}

func (f *faultyDB) CountChecksByEscalationPolicy(ctx context.Context, orgUID string) (map[string]int, error) {
	if err := f.err("CountChecksByEscalationPolicy"); err != nil {
		return nil, err
	}

	return f.Service.CountChecksByEscalationPolicy(ctx, orgUID)
}

func (f *faultyDB) CountCheckGroupsByEscalationPolicy(ctx context.Context, orgUID string) (map[string]int, error) {
	if err := f.err("CountCheckGroupsByEscalationPolicy"); err != nil {
		return nil, err
	}

	return f.Service.CountCheckGroupsByEscalationPolicy(ctx, orgUID)
}

func (f *faultyDB) ListChecks(
	ctx context.Context, orgUID string, filter *models.ListChecksFilter,
) ([]*models.Check, int64, error) {
	if err := f.err("ListChecks"); err != nil {
		return nil, 0, err
	}

	return f.Service.ListChecks(ctx, orgUID, filter)
}

func (f *faultyDB) ListCheckGroups(ctx context.Context, orgUID string) ([]*models.CheckGroup, error) {
	if err := f.err("ListCheckGroups"); err != nil {
		return nil, err
	}

	return f.Service.ListCheckGroups(ctx, orgUID)
}

func (f *faultyDB) ListOnCallSchedules(ctx context.Context, orgUID string) ([]*models.OnCallSchedule, error) {
	if err := f.err("ListOnCallSchedules"); err != nil {
		return nil, err
	}

	return f.Service.ListOnCallSchedules(ctx, orgUID)
}

func (f *faultyDB) ListSeverities(
	ctx context.Context, filter *models.ListSeveritiesFilter,
) ([]*models.Severity, error) {
	if err := f.err("ListSeverities"); err != nil {
		return nil, err
	}

	return f.Service.ListSeverities(ctx, filter)
}

func (f *faultyDB) ListChannels(
	ctx context.Context, filter *models.ListIntegrationsFilter,
) ([]*models.Integration, error) {
	if err := f.err("ListChannels"); err != nil {
		return nil, err
	}

	return f.Service.ListChannels(ctx, filter)
}

func (f *faultyDB) ListCheckChannelLinks(ctx context.Context, orgUID string) ([]*models.CheckConnection, error) {
	if err := f.err("ListCheckChannelLinks"); err != nil {
		return nil, err
	}

	return f.Service.ListCheckChannelLinks(ctx, orgUID)
}

func (f *faultyDB) ListMembersByOrg(ctx context.Context, orgUID string) ([]*models.OrganizationMember, error) {
	if err := f.err("ListMembersByOrg"); err != nil {
		return nil, err
	}

	return f.Service.ListMembersByOrg(ctx, orgUID)
}

func (f *faultyDB) ListUserContactsWithRoutes(
	ctx context.Context, userUID, orgUID string,
) ([]*models.UserNotificationRoute, error) {
	if err := f.err("ListUserContactsWithRoutes"); err != nil {
		return nil, err
	}

	return f.Service.ListUserContactsWithRoutes(ctx, userUID, orgUID)
}

func (f *faultyDB) ListCheckVersionsForPeriod(
	ctx context.Context, orgUID string, from, until time.Time,
) ([]*models.CheckVersion, error) {
	if err := f.err("ListCheckVersionsForPeriod"); err != nil {
		return nil, err
	}

	return f.Service.ListCheckVersionsForPeriod(ctx, orgUID, from, until)
}

// TestBuildReportsEveryDatabaseFailure: whichever read fails, Build returns
// the error rather than a report that would say "covered" by omission.
func TestBuildReportsEveryDatabaseFailure(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	svc := newSQLite(t)
	f := newFixture(t, svc)

	sched := models.NewOnCallSchedule(f.org.UID, "rota", "UTC", models.RotationTypeDaily)
	require.NoError(t, svc.CreateOnCallSchedule(f.ctx, sched))
	f.policy("rota", nil, []target{{kind: models.EscalationTargetSchedule, uid: &sched.UID}})

	now := time.Now()
	period := monitoringcoverage.Period{From: now.Add(-day), To: now}

	_, err := monitoringcoverage.Build(ctx, svc, f.org.UID, period, now)
	require.NoError(t, err)

	for _, failing := range []string{
		"ListEscalationPolicies", "GetOrganization", "ListEscalationPolicySteps", "ListEscalationPolicyTargets",
		"ListOnCallScheduleUsers", "CountChecksByEscalationPolicy", "CountCheckGroupsByEscalationPolicy",
		"ListChecks", "ListCheckGroups", "ListOnCallSchedules", "ListSeverities", "ListChannels",
		"ListCheckChannelLinks", "ListMembersByOrg", "ListUserContactsWithRoutes", "ListCheckVersionsForPeriod",
	} {
		_, err = monitoringcoverage.Build(ctx, &faultyDB{Service: svc, fail: failing}, f.org.UID, period, now)
		require.ErrorIs(t, err, errInjected, failing)
	}
}
