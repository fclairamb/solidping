package sqlite

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// targetsFaultEnv is a fresh database with one declared incident covering a
// check and a group, for the failure paths of the incident target writes
// (spec 2026-12-07-01). Each failure is a SQLite trigger that aborts one
// statement, so the error surfaces from the exact step under test.
type targetsFaultEnv struct {
	svc      *Service
	org      *models.Organization
	check    *models.Check
	group    *models.CheckGroup
	incident *models.Incident
}

func newTargetsFaultEnv(t *testing.T) *targetsFaultEnv {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = svc.Close() })
	r.NoError(svc.Initialize(ctx))

	env := &targetsFaultEnv{svc: svc}

	env.org = models.NewOrganization("faults", "Faults")
	r.NoError(svc.CreateOrganization(ctx, env.org))

	env.check = models.NewCheck(env.org.UID, "api", "http")
	r.NoError(svc.CreateCheck(ctx, env.check))

	env.group = models.NewCheckGroup(env.org.UID, "Payments", "payments")
	r.NoError(svc.CreateCheckGroup(ctx, env.group))

	env.incident = models.NewIncident(env.org.UID, "", time.Now(), "declared")
	env.incident.Source = models.IncidentSourceDeclared
	r.NoError(svc.CreateIncidentWithTargets(ctx, env.incident, []*models.IncidentTarget{
		models.NewIncidentCheckTarget(env.org.UID, env.incident.UID, env.check.UID, nil),
		models.NewIncidentGroupTarget(env.org.UID, env.incident.UID, env.group.UID, nil),
	}))

	return env
}

// abort installs a trigger that refuses `event` (e.g. "BEFORE DELETE ON t").
func (e *targetsFaultEnv) abort(t *testing.T, name, event string) {
	t.Helper()

	_, err := e.svc.DB().ExecContext(t.Context(),
		"CREATE TRIGGER "+name+" "+event+" BEGIN SELECT RAISE(ABORT, 'refused by test'); END")
	require.NoError(t, err)
}

func TestIncidentTargets_WriteFailures(t *testing.T) {
	t.Parallel()

	t.Run("insert", func(t *testing.T) {
		t.Parallel()

		env := newTargetsFaultEnv(t)
		env.abort(t, "no_insert", "BEFORE INSERT ON incident_targets")

		other := models.NewCheck(env.org.UID, "web", "http")
		require.NoError(t, env.svc.CreateCheck(t.Context(), other))

		_, err := env.svc.AddIncidentTargets(t.Context(), env.incident.UID, []*models.IncidentTarget{
			models.NewIncidentCheckTarget(env.org.UID, env.incident.UID, other.UID, nil),
		})
		require.Error(t, err)

		next := models.NewIncident(env.org.UID, "", time.Now(), "second")
		next.Source = models.IncidentSourceDeclared
		require.Error(t, env.svc.CreateIncidentWithTargets(t.Context(), next, []*models.IncidentTarget{
			models.NewIncidentCheckTarget(env.org.UID, next.UID, other.UID, nil),
		}))
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()

		env := newTargetsFaultEnv(t)
		targets, err := env.svc.ListIncidentTargets(t.Context(), env.incident.UID)
		require.NoError(t, err)

		env.abort(t, "no_delete", "BEFORE DELETE ON incident_targets")

		_, err = env.svc.RemoveIncidentTarget(t.Context(), env.incident.UID, targets[0].UID)
		require.Error(t, err)
		require.Error(t, env.svc.DeleteCheck(t.Context(), env.check.UID), "the delete rolls back")
	})

	t.Run("sync", func(t *testing.T) {
		t.Parallel()

		env := newTargetsFaultEnv(t)
		env.abort(t, "no_update", "BEFORE UPDATE ON incidents")

		require.Error(t, env.svc.DeleteCheckGroup(t.Context(), env.group.UID))

		_, err := env.svc.AddIncidentTargets(t.Context(), env.incident.UID, nil)
		require.Error(t, err)
	})

	t.Run("event", func(t *testing.T) {
		t.Parallel()

		env := newTargetsFaultEnv(t)
		env.abort(t, "no_event", "BEFORE INSERT ON events")

		require.Error(t, env.svc.DeleteCheck(t.Context(), env.check.UID))
	})

	t.Run("soft_delete", func(t *testing.T) {
		t.Parallel()

		env := newTargetsFaultEnv(t)
		env.abort(t, "no_group_update", "BEFORE UPDATE ON check_groups")
		require.Error(t, env.svc.DeleteCheckGroup(t.Context(), env.group.UID))

		auto := models.NewIncident(env.org.UID, env.check.UID, time.Now(), "automatic")
		require.NoError(t, env.svc.CreateIncident(t.Context(), auto))
		env.abort(t, "no_incident_update", "BEFORE UPDATE ON incidents")
		require.Error(t, env.svc.DeleteCheck(t.Context(), env.check.UID))
	})

	t.Run("lists", func(t *testing.T) {
		t.Parallel()

		env := newTargetsFaultEnv(t)
		_, err := env.svc.DB().ExecContext(t.Context(), "DROP TABLE incident_targets")
		require.NoError(t, err)

		_, err = env.svc.ListIncidentTargetsByIncidentUIDs(t.Context(), []string{env.incident.UID})
		require.Error(t, err)
		require.Error(t, env.svc.DeleteCheck(t.Context(), env.check.UID))
	})
}
