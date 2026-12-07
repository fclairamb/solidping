package jobtypes

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

var errTargetsFault = errors.New("refused by test")

// targetsFaultDB fails the methods named in fail (spec 2026-12-07-01).
type targetsFaultDB struct {
	db.Service

	fail string
}

func (f *targetsFaultDB) ListIncidentTargets(ctx context.Context, uid string) ([]*models.IncidentTarget, error) {
	if f.fail == "ListIncidentTargets" {
		return nil, errTargetsFault
	}

	return f.Service.ListIncidentTargets(ctx, uid)
}

func (f *targetsFaultDB) ListCheckUIDsByGroup(ctx context.Context, orgUID, groupUID string) ([]string, error) {
	if f.fail == "ListCheckUIDsByGroup" {
		return nil, errTargetsFault
	}

	return f.Service.ListCheckUIDsByGroup(ctx, orgUID, groupUID)
}

func (f *targetsFaultDB) ListChannelsForCheck(ctx context.Context, checkUID string) ([]*models.Integration, error) {
	if f.fail == "ListChannelsForCheck" {
		return nil, errTargetsFault
	}

	return f.Service.ListChannelsForCheck(ctx, checkUID)
}

func (f *targetsFaultDB) GetChecksByUIDs(
	ctx context.Context, orgUID string, uids []string,
) (map[string]*models.Check, error) {
	if f.fail == "GetChecksByUIDs" {
		return nil, errTargetsFault
	}

	return f.Service.GetChecksByUIDs(ctx, orgUID, uids)
}

func (f *targetsFaultDB) GetCheckGroupsByUIDs(
	ctx context.Context, orgUID string, uids []string,
) (map[string]*models.CheckGroup, error) {
	if f.fail == "GetCheckGroupsByUIDs" {
		return nil, errTargetsFault
	}

	return f.Service.GetCheckGroupsByUIDs(ctx, orgUID, uids)
}

// TestIncidentTargetHelpers_Failures: every helper surfaces a storage error,
// and the notification payload goes out without targets rather than failing.
func TestIncidentTargetHelpers_Failures(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newNotificationEnv(t)
	orgUID := env.org.UID

	group := models.NewCheckGroup(orgUID, "Payments", "payments")
	r.NoError(env.db.CreateCheckGroup(ctx, group))

	// The check is in the group too: covered twice, counted once.
	r.NoError(env.db.UpdateCheck(ctx, env.check.UID, &models.CheckUpdate{CheckGroupUID: &group.UID}))

	declared := declaredOn(t, env.reminderEnv, func(uid string) []*models.IncidentTarget {
		return []*models.IncidentTarget{
			models.NewIncidentCheckTarget(orgUID, uid, env.check.UID, nil),
			models.NewIncidentGroupTarget(orgUID, uid, group.UID, nil),
		}
	})

	covered, err := CoveredCheckUIDs(ctx, env.db, orgUID, []*models.IncidentTarget{
		models.NewIncidentCheckTarget(orgUID, declared.UID, env.check.UID, nil),
		models.NewIncidentGroupTarget(orgUID, declared.UID, group.UID, nil),
	})
	r.NoError(err)
	r.Equal([]string{env.check.UID}, covered)

	fdb := &targetsFaultDB{Service: env.db}

	for _, method := range []string{"ListIncidentTargets", "ListCheckUIDsByGroup", "ListChannelsForCheck"} {
		fdb.fail = method

		_, err = IncidentChannels(ctx, fdb, declared)
		r.ErrorIs(err, errTargetsFault, method)
	}

	for _, method := range []string{"ListIncidentTargets", "GetChecksByUIDs", "GetCheckGroupsByUIDs"} {
		fdb.fail = method

		_, err = LoadIncidentTargets(ctx, fdb, declared)
		r.ErrorIs(err, errTargetsFault, method)
	}

	fdb.fail = "ListIncidentTargets"

	_, err = LoadIncidentCheck(ctx, fdb, declared, false)
	r.ErrorIs(err, errTargetsFault)

	jctx := *env.jctx
	jctx.DBService = fdb
	r.Nil(resolveIncidentTargets(ctx, &jctx, slog.Default(), declared))
}

func TestCheckDisplayName(t *testing.T) {
	t.Parallel()

	name, slug := "API", "api"
	r := require.New(t)
	r.Equal("API", checkDisplayName(&models.Check{UID: "u", Name: &name, Slug: &slug}))
	r.Equal("api", checkDisplayName(&models.Check{UID: "u", Slug: &slug}))
	r.Equal("u", checkDisplayName(&models.Check{UID: "u"}))
}
