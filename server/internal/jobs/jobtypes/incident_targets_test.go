package jobtypes

import (
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/integrations/telegram"
)

// declaredOn creates a declared incident and its target rows (spec 2026-12-07-01).
func declaredOn(
	t *testing.T, env *reminderEnv, targets func(incidentUID string) []*models.IncidentTarget,
) *models.Incident {
	t.Helper()

	incident := models.NewIncident(env.org.UID, "", time.Now(), "payments are slow")
	incident.Source = models.IncidentSourceDeclared
	require.NoError(t, env.db.CreateIncidentWithTargets(t.Context(), incident, targets(incident.UID)))

	return incident
}

// TestLoadIncidentCheck_DeclaredTargets: one check target is that check, one
// group target the stand-in carrying the group, several targets or none the
// bare stand-in (so the org's default policy applies), never the first one's.
func TestLoadIncidentCheck_DeclaredTargets(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newReminderEnv(t)
	orgUID := env.org.UID

	group := models.NewCheckGroup(orgUID, "Payments", "payments")
	r.NoError(env.db.CreateCheckGroup(ctx, group))

	onCheck := declaredOn(t, env, func(uid string) []*models.IncidentTarget {
		return []*models.IncidentTarget{models.NewIncidentCheckTarget(orgUID, uid, env.check.UID, nil)}
	})
	check, err := LoadIncidentCheck(ctx, env.db, onCheck, false)
	r.NoError(err)
	r.Equal(env.check.UID, check.UID)

	onGroup := declaredOn(t, env, func(uid string) []*models.IncidentTarget {
		return []*models.IncidentTarget{models.NewIncidentGroupTarget(orgUID, uid, group.UID, nil)}
	})
	check, err = LoadIncidentCheck(ctx, env.db, onGroup, false)
	r.NoError(err)
	r.Empty(check.UID)
	r.Equal(group.UID, *check.CheckGroupUID)

	onBoth := declaredOn(t, env, func(uid string) []*models.IncidentTarget {
		return []*models.IncidentTarget{
			models.NewIncidentCheckTarget(orgUID, uid, env.check.UID, nil),
			models.NewIncidentGroupTarget(orgUID, uid, group.UID, nil),
		}
	})
	check, err = LoadIncidentCheck(ctx, env.db, onBoth, false)
	r.NoError(err)
	r.Empty(check.UID)
	r.Nil(check.CheckGroupUID)

	onNothing := declaredOn(t, env, func(string) []*models.IncidentTarget { return nil })
	check, err = LoadIncidentCheck(ctx, env.db, onNothing, true)
	r.NoError(err)
	r.Equal("payments are slow", *check.Name)

	// A check incident still reads its own check, deleted or not.
	check, err = LoadIncidentCheck(ctx, env.db, env.incident, true)
	r.NoError(err)
	r.Equal(env.check.UID, check.UID)
}

// TestIncidentChannels_Declared: the union of the covered checks' channels,
// group members included, deduplicated; the org's defaults when empty.
func TestIncidentChannels_Declared(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newReminderEnv(t)
	orgUID := env.org.UID

	group := models.NewCheckGroup(orgUID, "Payments", "payments")
	r.NoError(env.db.CreateCheckGroup(ctx, group))

	member := models.NewCheck(orgUID, "billing", "http")
	member.CheckGroupUID = &group.UID
	r.NoError(env.db.CreateCheck(ctx, member))

	extra := models.NewIntegration(orgUID, models.ConnectionTypeWebhook, "billing-ops")
	extra.Enabled = true
	r.NoError(env.db.CreateChannel(ctx, extra))
	r.NoError(env.db.CreateCheckConnection(ctx, models.NewCheckConnection(member.UID, extra.UID, orgUID)))
	r.NoError(env.db.CreateCheckConnection(ctx, models.NewCheckConnection(member.UID, env.webhook.UID, orgUID)))

	before, err := env.db.ListChannelsForCheck(ctx, env.check.UID)
	r.NoError(err)

	declared := declaredOn(t, env, func(uid string) []*models.IncidentTarget {
		return []*models.IncidentTarget{
			models.NewIncidentCheckTarget(orgUID, uid, env.check.UID, nil),
			models.NewIncidentGroupTarget(orgUID, uid, group.UID, nil),
		}
	})

	conns, err := IncidentChannels(ctx, env.db, declared)
	r.NoError(err)
	r.Len(conns, len(before)+1, "the shared channel counts once")

	def := models.NewIntegration(orgUID, models.ConnectionTypeWebhook, "default")
	def.Enabled = true
	def.IsDefault = true
	r.NoError(env.db.CreateChannel(ctx, def))

	bare := declaredOn(t, env, func(string) []*models.IncidentTarget { return nil })
	conns, err = IncidentChannels(ctx, env.db, bare)
	r.NoError(err)
	r.Len(conns, 1)
	r.Equal(def.UID, conns[0].UID)

	conns, err = IncidentChannels(ctx, env.db, env.incident)
	r.NoError(err)
	r.Len(conns, len(before), "a check incident reaches its check's channels")

	conns, err = IncidentChannels(ctx, env.db, &models.Incident{Source: models.IncidentSourceCheck})
	r.NoError(err)
	r.Empty(conns)
}

// TestNotificationPayload_Targets: a declared incident's notification names
// its targets; any other incident carries none.
func TestNotificationPayload_Targets(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newNotificationEnv(t)
	orgUID := env.org.UID

	group := models.NewCheckGroup(orgUID, "Payments", "payments")
	r.NoError(env.db.CreateCheckGroup(ctx, group))

	declared := declaredOn(t, env.reminderEnv, func(uid string) []*models.IncidentTarget {
		return []*models.IncidentTarget{
			models.NewIncidentCheckTarget(orgUID, uid, env.check.UID, nil),
			models.NewIncidentGroupTarget(orgUID, uid, group.UID, nil),
		}
	})

	run := &NotificationJobRun{}
	built := run.buildPayload(ctx, env.jctx, slog.Default(), env.webhook, declared, &models.Check{}, false)
	r.Len(built.Targets, 2)

	names := map[string]string{}
	for _, target := range built.Targets {
		names[target.CheckUID+target.CheckGroupUID] = target.Name
	}

	r.Equal("api", names[env.check.UID])
	r.Equal("Payments", names[group.UID])

	built = run.buildPayload(ctx, env.jctx, slog.Default(), env.webhook, env.incident, env.check, false)
	r.Nil(built.Targets)
}

// TestTelegramAlertParams_Targets: a Telegram page for a declared incident
// names its targets like the Slack and email bodies; any other incident
// carries no targets line.
func TestTelegramAlertParams_Targets(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	env := newNotificationEnv(t)
	orgUID := env.org.UID

	group := models.NewCheckGroup(orgUID, "Payments", "payments")
	r.NoError(env.db.CreateCheckGroup(ctx, group))

	declared := declaredOn(t, env.reminderEnv, func(uid string) []*models.IncidentTarget {
		return []*models.IncidentTarget{
			models.NewIncidentCheckTarget(orgUID, uid, env.check.UID, nil),
			models.NewIncidentGroupTarget(orgUID, uid, group.UID, nil),
		}
	})

	params := telegramAlertParams(ctx, env.jctx, slog.Default(), declared)
	r.Contains(params.Targets, "api")
	r.Contains(params.Targets, "Payments (group)")
	r.Contains(telegram.BuildAlertHTML(params), "<b>Affects:</b> ")

	plain := telegramAlertParams(ctx, env.jctx, slog.Default(), env.incident)
	r.Empty(plain.Targets)
	r.NotContains(telegram.BuildAlertHTML(plain), "Affects")
}
