package checkworker

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestPassiveEvaluatorDoesNotDoubleInvert: a heartbeat with `inverted` on
// stores its on-time beat as a flipped row (down, original_status up). The
// next evaluation must derive its verdict from the RAW status through
// resultinvert.RawStatus — `up` on time — and then that verdict is inverted
// once, at its own save site, so the evaluation row lands `down` again. The
// failure mode this pins is a double inversion (`up`), which would page on a
// healthy sender.
func TestPassiveEvaluatorDoesNotDoubleInvert(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env, ctx := newPassiveEvalEnv(t)
	evaluator := env.evaluator(t, "jobs-node-a")

	check, _ := env.passiveCheck(t, "heartbeat")
	r.NoError(env.db.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Inverted: boolPtr(true)}))
	env.age(t, check, time.Hour)

	// The beat the heartbeat ingest wrote: raw `up`, already flipped at save.
	beat := env.signal(t, check, models.ResultStatusDown, time.Now().Add(-10*time.Second))
	_, err := env.db.DB().NewUpdate().Model((*models.Result)(nil)).
		Set("output = ?", models.JSONMap{
			"message":         "Heartbeat received",
			"inverted":        true,
			"original_status": "up",
		}).
		Where("uid = ?", beat.UID).Exec(ctx)
	r.NoError(err)

	_, _, err = evaluator.RunOnce(ctx)
	r.NoError(err)

	rows := env.evaluations(t, check.UID)
	r.Len(rows, 1)
	// Evaluation verdict: raw up, on time -> evaluation status up -> inverted
	// at save -> stored down. Original status of the evaluation is the raw up.
	r.Equal(int(models.ResultStatusDown), *rows[0].Status)
	r.Equal(true, rows[0].Output["inverted"])
	r.Equal("up", rows[0].Output["original_status"])
	// The evaluation's own verdict said "on time" (raw up); the flip rewrote
	// the message but kept it under original_message.
	r.Contains(rows[0].Output["original_message"], "on time")
	r.Equal("Heartbeat on time", rows[0].Output["original_message"])
}

// TestPassiveEvaluatorReadsRawFailureBeat: an inverted check's deliberate
// failure beat (raw down, stored up) must evaluate as a failure, not as the
// healthy case.
func TestPassiveEvaluatorReadsRawFailureBeat(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	env, ctx := newPassiveEvalEnv(t)
	evaluator := env.evaluator(t, "jobs-node-a")

	check, _ := env.passiveCheck(t, "heartbeat")
	r.NoError(env.db.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Inverted: boolPtr(true)}))
	env.age(t, check, time.Hour)

	beat := env.signal(t, check, models.ResultStatusUp, time.Now().Add(-10*time.Second))
	_, err := env.db.DB().NewUpdate().Model((*models.Result)(nil)).
		Set("output = ?", models.JSONMap{
			"message":         "Heartbeat received",
			"inverted":        true,
			"original_status": "down",
		}).
		Where("uid = ?", beat.UID).Exec(ctx)
	r.NoError(err)

	_, _, err = evaluator.RunOnce(ctx)
	r.NoError(err)

	rows := env.evaluations(t, check.UID)
	r.Len(rows, 1)
	// Raw down -> evaluation down (message from passiveFailedSignalMessage)
	// -> inverted at save -> stored up.
	r.Equal(int(models.ResultStatusUp), *rows[0].Status)
	r.Equal("down", rows[0].Output["original_status"])
}

func boolPtr(v bool) *bool { return &v }
