package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Enrollment of a device by its code (agents.DeviceCode). An approved code is
// an ordinary one-shot enrollment token whose hash is the code's.

// AgentByPublicKey returns the agent that holds an Ed25519 public key, active
// or revoked, or nil.
func AgentByPublicKey(ctx context.Context, idb bun.IDB, publicKey string) (*models.Agent, error) {
	return findAgent(ctx, idb, "ed25519_public_key = ?", publicKey)
}

// AgentByFingerprintPrefix returns the agent whose key fingerprint starts with
// prefix (lowercase hex), active or revoked, or nil.
func AgentByFingerprintPrefix(ctx context.Context, idb bun.IDB, prefix string) (*models.Agent, error) {
	return findAgent(ctx, idb, "fingerprint LIKE ?", prefix+"%")
}

func findAgent(ctx context.Context, idb bun.IDB, where, arg string) (*models.Agent, error) {
	var agent models.Agent

	err := idb.NewSelect().Model(&agent).Where(where, arg).Where("deleted_at IS NULL").Limit(1).Scan(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil //nolint:nilnil // no agent is a normal answer here
	}

	if err != nil {
		return nil, fmt.Errorf("find agent: %w", err)
	}

	return &agent, nil
}

// SetAgentDescription stores what an agent says it is, nil to forget it.
func SetAgentDescription(
	ctx context.Context, idb bun.IDB, agent *models.Agent, description *models.AgentDescription,
) error {
	if agent.Description.Equal(description) {
		return nil
	}

	agent.Description, agent.UpdatedAt = description, time.Now()

	_, err := idb.NewUpdate().Model(agent).Column("description", "updated_at").WherePK().Exec(ctx)
	if err != nil {
		return fmt.Errorf("set agent description: %w", err)
	}

	return nil
}

// RetireEnrollmentTokens soft-deletes the tokens with this hash that are used,
// expired or orgUID's own, so the hash can be stored again. A live token of
// another organization stays, and makes the next insert fail.
func RetireEnrollmentTokens(ctx context.Context, idb bun.IDB, hash, orgUID string, now time.Time) error {
	_, err := idb.NewUpdate().
		Model((*models.AgentEnrollmentToken)(nil)).
		Set("deleted_at = ?", now).
		Where("token_hash = ?", hash).
		Where("deleted_at IS NULL").
		Where("(used_at IS NOT NULL OR expires_at <= ? OR organization_uid = ?)", now, orgUID).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("retire enrollment tokens: %w", err)
	}

	return nil
}
