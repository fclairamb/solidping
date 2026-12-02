package rewraptask_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/agents"
	"github.com/fclairamb/solidping/server/internal/rewraptask"
	"github.com/fclairamb/solidping/server/internal/sealing"
)

// exec runs raw SQL on the harness database (triggers that make a write fail).
func (h *harness) exec(query string) {
	h.t.Helper()

	_, err := h.db.DB().ExecContext(h.t.Context(), query)
	require.NoError(h.t, err)
}

// createRegion adds an empty private region to the harness org.
func (h *harness) createRegion(slug string) {
	h.t.Helper()

	_, err := h.admin.CreatePrivateRegion(h.t.Context(), h.org.Slug, &agents.CreatePrivateRegionRequest{Slug: slug})
	require.NoError(h.t, err)
}

// pendingCheckUIDs lists the checks with a pending re-wrap.
func (h *harness) pendingCheckUIDs() []string {
	h.t.Helper()

	var tasks []*models.WorkerTask
	require.NoError(h.t, h.db.DB().NewSelect().Model(&tasks).
		Where("kind = ?", rewraptask.Kind).
		Where("status = ?", models.WorkerTaskStatusPending).
		Scan(h.t.Context()))

	out := make([]string, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, *task.CheckUID)
	}

	return out
}

// TestRewrapRegion starts a re-wrap for the region's checks whose blob is not
// sealed to its current recipients, and only those.
func TestRewrapRegion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	h := newHarness(t)
	ctx := t.Context()

	first := h.enroll("first", true)
	stale := h.sealedCheck("acme-stale", map[string]any{"password": "s3cret"}, first.keys.X25519Recipient)
	second := h.enroll("second", true)
	current := h.sealedCheck("acme-current", map[string]any{"password": "s3cret"},
		first.keys.X25519Recipient, second.keys.X25519Recipient)

	elsewhere := h.sealedCheck("acme-elsewhere", map[string]any{"password": "s3cret"}, first.keys.X25519Recipient)
	_, err := h.db.DB().NewUpdate().Model((*models.Check)(nil)).
		Set("regions = ?", `["eu-west-1"]`).Where("uid = ?", elsewhere.UID).Exec(ctx)
	r.NoError(err)

	// A region without agents has nothing to seal to: nothing starts.
	h.createRegion("dc2")
	r.NoError(h.srv.RewrapRegion(ctx, h.org.UID, "@dc2"))
	r.Empty(h.pendingCheckUIDs())

	r.NoError(h.srv.RewrapRegion(ctx, h.org.UID, testRegion))
	r.Equal([]string{stale.UID}, h.pendingCheckUIDs(), "only the stale check of the region")
	r.NotContains(h.pendingCheckUIDs(), current.UID, "an up-to-date check is left alone")
}

// TestRewrapRegion_NoAgentRegion: a check of a region without agents has no
// recipients and is skipped.
func TestRewrapRegion_NoAgentRegion(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	h := newHarness(t)
	ctx := t.Context()

	holder := h.enroll("holder", true)
	check := h.sealedCheck("acme-api", map[string]any{"password": "s3cret"}, holder.keys.X25519Recipient)

	h.createRegion("dc2")
	_, err := h.db.DB().NewUpdate().Model((*models.Check)(nil)).
		Set("regions = ?", `["@dc2"]`).Where("uid = ?", check.UID).Exec(ctx)
	r.NoError(err)

	r.NoError(h.srv.RewrapRegion(ctx, h.org.UID, "@dc2"))
	r.Empty(h.pendingCheckUIDs())
}

// TestRewrapAfterRotation_NoCheck: an agent whose old key no blob lists
// starts nothing; its previous key is cleared right away.
func TestRewrapAfterRotation_NoCheck(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	h := newHarness(t)

	only := h.enroll("only", true)
	rot := h.rotate(only)

	r.NoError(h.srv.RewrapAfterRotation(t.Context(), h.org.UID, only.agent.UID,
		credentials.RecipientFingerprint(rot.oldKey)))
	r.Empty(h.pendingCheckUIDs())
	r.Nil(h.previousKey(only.agent.UID))
}

// TestRewrap_DatabaseFailures: a database failure is returned, not reported
// as a check outcome.
func TestRewrap_DatabaseFailures(t *testing.T) {
	t.Parallel()

	t.Run("task creation refused", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		h := newHarness(t)
		ctx := t.Context()

		only := h.enroll("only", true)
		check := h.sealedCheck("acme-api", map[string]any{"password": "s3cret"}, only.keys.X25519Recipient)
		rot := h.rotate(only)

		h.exec(`CREATE TRIGGER refuse_task BEFORE INSERT ON worker_tasks
			BEGIN SELECT RAISE(ABORT, 'task refused'); END`)

		r.ErrorContains(h.srv.RewrapAfterRotation(ctx, h.org.UID, only.agent.UID,
			credentials.RecipientFingerprint(rot.oldKey)), "task refused")

		_, err := h.srv.StartForAgent(ctx, h.org.UID, only.agent.UID, []*models.Check{check})
		r.ErrorContains(err, "task refused")
	})

	t.Run("closed database", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		h := newHarness(t)
		ctx := t.Context()

		only := h.enroll("only", true)
		check := h.sealedCheck("acme-api", map[string]any{"password": "s3cret"}, only.keys.X25519Recipient)

		r.NoError(h.db.Close())

		r.Error(h.srv.RewrapAfterRotation(ctx, h.org.UID, only.agent.UID,
			credentials.RecipientFingerprint(only.keys.X25519Recipient)))
		r.Error(h.srv.RewrapRegion(ctx, h.org.UID, testRegion))

		_, err := h.srv.StartForAgent(ctx, h.org.UID, only.agent.UID, []*models.Check{check})
		r.Error(err)
	})
}

// TestRotation_PreviousKeyClearFailureKeepsTheRewrap: the re-wrap is stored
// even when clearing the previous key fails (best effort, the hourly sweep
// retries).
func TestRotation_PreviousKeyClearFailureKeepsTheRewrap(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	h := newHarness(t)
	ctx := t.Context()

	only := h.enroll("only", true)
	check := h.sealedCheck("acme-api", map[string]any{"password": "s3cret"}, only.keys.X25519Recipient)
	rot := h.rotate(only)

	r.NoError(h.srv.RewrapAfterRotation(ctx, h.org.UID, only.agent.UID,
		credentials.RecipientFingerprint(rot.oldKey)))

	claim := h.claim(rot.agent)
	r.NotNil(claim)

	h.exec(`CREATE TRIGGER refuse_clear BEFORE UPDATE OF previous_sealing_public_key ON agents
		BEGIN SELECT RAISE(ABORT, 'clear refused'); END`)

	h.run(claim, rot.agent, rot.newIdentity, rot.oldIdentity)
	r.Equal(models.WorkerTaskStatusDone, h.task(claim.UID).Status)
	r.False(needsReseal(t, h, check, rot.newKey), "the re-wrap is stored")
	r.NotNil(h.previousKey(only.agent.UID), "the clear failed: the sweep retries")
}

// TestRewrap_MixedRecipientKindsRefused: a check of a hybrid per-agent region
// and of a region with a classic shared key has recipients of both kinds,
// which no blob can be sealed to: the result is refused.
func TestRewrap_MixedRecipientKindsRefused(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	h := newHarness(t)
	ctx := t.Context()

	holder := h.enroll("holder", true)
	check := h.sealedCheck("acme-api", map[string]any{"password": "s3cret"}, holder.keys.X25519Recipient)
	before := *check.ConfigSealed

	h.createRegion("dc2")

	_, classic, err := credentials.GenerateClassicKeypairForLegacyServer()
	r.NoError(err)

	key, err := sealing.NewRegionKey(classic, time.Now())
	r.NoError(err)
	r.NoError(sealing.SetRegionKeys(ctx, h.db, h.org.UID, map[string]sealing.RegionKey{"@dc2": key}))

	_, err = h.db.DB().NewUpdate().Model((*models.Check)(nil)).
		Set("regions = ?", `["@dc1","@dc2"]`).Where("uid = ?", check.UID).Exec(ctx)
	r.NoError(err)

	outcome := startOne(t, h, h.reload(check))
	r.Equal("pending", outcome.Status, outcome.ErrorCode)

	claim := h.claim(holder.agent)
	r.NotNil(claim)

	recipients, err := sealing.RecipientsForRegions(ctx, h.db, h.org.UID, []string{testRegion, "@dc2"})
	r.NoError(err)

	body, err := json.Marshal(rewraptask.Result{
		CT:           "unused",
		Fingerprints: sealing.SortedFingerprints(recipients),
		Challenge:    answer(t, claim, holder.keys.X25519Identity),
	})
	r.NoError(err)
	r.NoError(h.tasks.Finish(ctx, claim.UID, holder.agent.UID, body))

	task := h.task(outcome.TaskUID)
	r.Equal(models.WorkerTaskStatusFailed, task.Status)
	r.Equal(rewraptask.CodeInvalidResult, *task.ErrorCode)
	r.Equal(before, *h.reload(check).ConfigSealed)
}
