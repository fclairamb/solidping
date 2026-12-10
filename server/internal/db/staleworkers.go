package db

import (
	"context"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	agentcrypto "github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Internal check slug prefixes: each server worker process records its own
// stats on the internal checks "int-checks-<slug>" (check worker) and
// "int-jobs-<slug>" (job worker).
const (
	internalCheckWorkerPrefix = "int-checks-"
	internalJobWorkerPrefix   = "int-jobs-"
)

// RetireStaleServerWorkers soft-deletes the workers rows of server processes
// not seen since before, together with their internal checks, and returns how
// many workers it retired.
//
// A server's worker is named after its hostname unless SP_NODE_NAME is set. In
// a container the hostname is the container ID, so every recreate (each
// upgrade) registers a new worker and two new internal checks, and the old ones
// were kept forever. A process that comes back after the window registers
// again under its slug, as on a first start.
//
// The rows of deported agents (agents.IsWorkerSlug) are left alone: their
// lifecycle follows the agent row (RetireAgentWorkerRows).
func RetireStaleServerWorkers(ctx context.Context, idb bun.IDB, before, now time.Time) (int, error) {
	var workers []*models.Worker

	if err := idb.NewSelect().Model(&workers).
		Column("uid", "slug").
		Where("deleted_at IS NULL").
		Where("(last_active_at < ?) OR (last_active_at IS NULL AND created_at < ?)", before, before).
		Scan(ctx); err != nil {
		return 0, fmt.Errorf("list stale workers: %w", err)
	}

	uids := make([]string, 0, len(workers))
	checkSlugs := make([]string, 0, 2*len(workers))

	for _, worker := range workers {
		if agentcrypto.IsWorkerSlug(worker.Slug) {
			continue
		}

		uids = append(uids, worker.UID)
		checkSlugs = append(checkSlugs, internalCheckWorkerPrefix+worker.Slug, internalJobWorkerPrefix+worker.Slug)
	}

	if len(uids) == 0 {
		return 0, nil
	}

	if _, err := idb.NewUpdate().Model((*models.Check)(nil)).
		Set("deleted_at = ?", now).
		Where("internal = ?", true).
		Where("deleted_at IS NULL").
		Where("slug IN (?)", bun.List(checkSlugs)).
		Exec(ctx); err != nil {
		return 0, fmt.Errorf("delete internal checks of stale workers: %w", err)
	}

	if _, err := idb.NewUpdate().Model((*models.Worker)(nil)).
		Set("deleted_at = ?", now).
		Where("uid IN (?)", bun.List(uids)).
		Where("deleted_at IS NULL").
		Exec(ctx); err != nil {
		return 0, fmt.Errorf("delete stale workers: %w", err)
	}

	return len(uids), nil
}
