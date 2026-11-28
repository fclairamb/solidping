// Package configpatch applies the config patch a check result carries (what a
// run learned about its target, today the vendor-status page format) to the
// check's stored config. It runs in the server-side result path shared by
// in-process workers (checkworker/backend.DirectBackend) and agent results
// (handlers/workers.Service), so a run on a private agent, which has no
// database access, is patched too.
package configpatch

import (
	"context"
	"log/slog"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// allowedKeys lists, per check type, the config keys a result may set. An
// agent is not trusted to write anything else.
func allowedKeys(checkType string) []string {
	if checkType == string(checkerdef.CheckTypeVendorStatus) {
		return []string{"format", "pageSlug"}
	}

	return nil
}

// Store is the slice of db.Service the patch needs.
type Store interface {
	PatchCheckConfig(ctx context.Context, checkUID string, patch map[string]any) (bool, error)
}

// Apply stores patch in job's check config. Best-effort: a failure is logged
// and never returned, because it must not cost the result that carried it; the
// next run learns the same thing again and retries.
func Apply(ctx context.Context, store Store, job *models.CheckJob, patch map[string]any) {
	if job == nil || len(patch) == 0 {
		return
	}

	allowed := allowedKeys(job.Type)

	filtered := map[string]any{db.ConfigPatchURLKey: patch[db.ConfigPatchURLKey]}

	for _, key := range allowed {
		if value, present := patch[key]; present {
			filtered[key] = value
		}
	}

	if len(filtered) == 1 {
		return
	}

	if _, err := store.PatchCheckConfig(ctx, job.CheckUID, filtered); err != nil {
		slog.WarnContext(ctx, "Failed to store the config patch of a result",
			"error", err, "check_uid", job.CheckUID)
	}
}
