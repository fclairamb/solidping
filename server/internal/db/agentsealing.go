package db

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Sealing key rotation of an agent (issue #1177 part B). These helpers take a
// bun.IDB so the rotation, the enrollment and the re-wrap can run them in
// their own transaction.

// RecordAgentSealingKey adds the fingerprint of a sealing key to the agent's
// key history. Recording it twice is a no-op.
func RecordAgentSealingKey(ctx context.Context, idb bun.IDB, agentUID, recipient string, now time.Time) error {
	if agentUID == "" || recipient == "" {
		return nil
	}

	row := &models.AgentSealingKeyHistory{
		AgentUID:    agentUID,
		Fingerprint: credentials.RecipientFingerprint(recipient),
		CreatedAt:   now,
	}

	if _, err := idb.NewInsert().Model(row).On("CONFLICT (agent_uid, fingerprint) DO NOTHING").Exec(ctx); err != nil {
		return fmt.Errorf("record agent sealing key: %w", err)
	}

	return nil
}

// AgentSealingKeyUsed reports whether the agent ever registered the sealing
// key of this fingerprint.
func AgentSealingKeyUsed(ctx context.Context, idb bun.IDB, agentUID, fingerprint string) (bool, error) {
	exists, err := idb.NewSelect().
		Model((*models.AgentSealingKeyHistory)(nil)).
		Where("agent_uid = ?", agentUID).
		Where("fingerprint = ?", fingerprint).
		Exists(ctx)
	if err != nil {
		return false, fmt.Errorf("read agent sealing key history: %w", err)
	}

	return exists, nil
}

// RotateAgentSealingKey moves the agent's current sealing key to
// previous_sealing_public_key and registers newKey, only while oldKey is still
// the current one. It records both keys in the history and reports whether it
// rotated (false: another rotation won the race).
func RotateAgentSealingKey(
	ctx context.Context, idb bun.IDB, agentUID, oldKey, newKey string, now time.Time,
) (bool, error) {
	res, err := idb.NewUpdate().
		Model((*models.Agent)(nil)).
		Set("sealing_public_key = ?", newKey).
		Set("previous_sealing_public_key = ?", oldKey).
		Set("updated_at = ?", now).
		Where("uid = ?", agentUID).
		Where("sealing_public_key = ?", oldKey).
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("rotate agent sealing key: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}

	// The old key too: an agent enrolled before the history existed has no row
	// for it (the SQLite migration cannot compute the fingerprint).
	if err := RecordAgentSealingKey(ctx, idb, agentUID, oldKey, now); err != nil {
		return false, err
	}

	if err := RecordAgentSealingKey(ctx, idb, agentUID, newKey, now); err != nil {
		return false, err
	}

	return true, nil
}

// ChecksSealedToFingerprint returns the live checks of the org whose sealed
// blob lists the fingerprint. Check jobs carry a copy of their check's blob,
// and no other sealed blob of the server lists an agent key.
func ChecksSealedToFingerprint(
	ctx context.Context, idb bun.IDB, orgUID, fingerprint string,
) ([]*models.Check, error) {
	if orgUID == "" || fingerprint == "" {
		return nil, nil
	}

	var rows []*models.Check

	if err := idb.NewSelect().
		Model(&rows).
		Where("organization_uid = ?", orgUID).
		Where("deleted_at IS NULL").
		Where("config_sealed IS NOT NULL").
		Scan(ctx); err != nil {
		return nil, fmt.Errorf("list sealed checks: %w", err)
	}

	out := make([]*models.Check, 0, len(rows))

	for _, check := range rows {
		fingerprints, err := credentials.SealedRecipientFingerprints(*check.ConfigSealed)
		if err != nil {
			continue
		}

		if slices.Contains(fingerprints, fingerprint) {
			out = append(out, check)
		}
	}

	return out, nil
}

// SealingKeyInUse reports whether a live check of the org still lists the
// fingerprint.
func SealingKeyInUse(ctx context.Context, idb bun.IDB, orgUID, fingerprint string) (bool, error) {
	checks, err := ChecksSealedToFingerprint(ctx, idb, orgUID, fingerprint)
	if err != nil {
		return false, err
	}

	return len(checks) > 0, nil
}

// ClearUnusedPreviousSealingKeys clears previous_sealing_public_key on the
// agents (of orgUID, or of every org when empty) whose previous key no blob
// lists any more. It returns the agents it cleared it for.
func ClearUnusedPreviousSealingKeys(ctx context.Context, idb bun.IDB, orgUID string) ([]string, error) {
	var agents []*models.Agent

	query := idb.NewSelect().
		Model(&agents).
		Where("previous_sealing_public_key IS NOT NULL").
		Where("deleted_at IS NULL")
	if orgUID != "" {
		query = query.Where("organization_uid = ?", orgUID)
	}

	if err := query.Scan(ctx); err != nil {
		return nil, fmt.Errorf("list agents with a previous sealing key: %w", err)
	}

	var cleared []string

	for _, agent := range agents {
		previous := *agent.PreviousSealingPublicKey

		inUse, err := SealingKeyInUse(ctx, idb, agent.OrgUID(), credentials.RecipientFingerprint(previous))
		if err != nil {
			return cleared, err
		}

		if inUse {
			continue
		}

		if _, err := idb.NewUpdate().
			Model((*models.Agent)(nil)).
			Set("previous_sealing_public_key = NULL").
			Where("uid = ?", agent.UID).
			Where("previous_sealing_public_key = ?", previous).
			Exec(ctx); err != nil {
			return cleared, fmt.Errorf("clear previous sealing key: %w", err)
		}

		cleared = append(cleared, agent.UID)
	}

	return cleared, nil
}

// SetAgentNextSealingKey registers newKey as the agent's next sealing key
// (issue #1177 part C: a hybrid key in a per-agent region still sealed to
// classic keys), only while currentKey is still the current one. It records
// the key in the history and reports whether it stored it.
func SetAgentNextSealingKey(
	ctx context.Context, idb bun.IDB, agentUID, currentKey, newKey string, now time.Time,
) (bool, error) {
	res, err := idb.NewUpdate().
		Model((*models.Agent)(nil)).
		Set("next_sealing_public_key = ?", newKey).
		Set("updated_at = ?", now).
		Where("uid = ?", agentUID).
		Where("sealing_public_key = ?", currentKey).
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("set agent next sealing key: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}

	if err := RecordAgentSealingKey(ctx, idb, agentUID, newKey, now); err != nil {
		return false, err
	}

	return true, nil
}

// AdoptAgentSealingKey makes newKey the current key of an agent that has
// none (out of sync after its region switched, issue #1177 part C), and
// clears its next key. It reports whether it stored it.
func AdoptAgentSealingKey(ctx context.Context, idb bun.IDB, agentUID, newKey string, now time.Time) (bool, error) {
	res, err := idb.NewUpdate().
		Model((*models.Agent)(nil)).
		Set("sealing_public_key = ?", newKey).
		Set("next_sealing_public_key = NULL").
		Set("updated_at = ?", now).
		Where("uid = ?", agentUID).
		Where("sealing_public_key = ''").
		Exec(ctx)
	if err != nil {
		return false, fmt.Errorf("adopt agent sealing key: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}

	if err := RecordAgentSealingKey(ctx, idb, agentUID, newKey, now); err != nil {
		return false, err
	}

	return true, nil
}

// DeferAgentSealingKey moves a just-enrolled agent's key to next (current
// empty): it enrolled with a hybrid key in a per-agent region still sealed to
// classic keys, and waits for the region's switch (issue #1177 part C).
func DeferAgentSealingKey(ctx context.Context, idb bun.IDB, agentUID, key string, now time.Time) error {
	if _, err := idb.NewUpdate().
		Model((*models.Agent)(nil)).
		Set("next_sealing_public_key = sealing_public_key").
		Set("sealing_public_key = ''").
		Set("updated_at = ?", now).
		Where("uid = ?", agentUID).
		Where("sealing_public_key = ?", key).
		Exec(ctx); err != nil {
		return fmt.Errorf("defer agent sealing key: %w", err)
	}

	return nil
}
