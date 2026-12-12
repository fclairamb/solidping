package app

import (
	"context"
	"log/slog"
	"slices"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// warnUnknownPolicyIDs logs a WARN for every id in the check type /
// integration allow and deny lists that matches no known type (typo guard,
// spec 2026-12-12-06). It never fails: an unknown id is simply ignored.
func warnUnknownPolicyIDs(ctx context.Context, cfg *config.Config) {
	metas := checkerdef.ListCheckTypeMetas()
	checkTypes := make([]string, 0, len(metas))

	for idx := range metas {
		checkTypes = append(checkTypes, string(metas[idx].Type))
	}

	allConn := models.AllConnectionTypes()
	connTypes := make([]string, 0, len(allConn))

	for _, t := range allConn {
		connTypes = append(connTypes, string(t))
	}

	policy := cfg.Policy()

	warnUnknown(ctx, "checkers.enabled", policy.CheckersEnabled, checkTypes)
	warnUnknown(ctx, "checkers.disabled", policy.CheckersDisabled, checkTypes)
	warnUnknown(ctx, "integrations.enabled", policy.IntegrationsEnabled, connTypes)
	warnUnknown(ctx, "integrations.disabled", policy.IntegrationsDisabled, connTypes)
}

func warnUnknown(ctx context.Context, key string, ids, known []string) {
	for _, id := range ids {
		if !slices.Contains(known, id) {
			slog.WarnContext(ctx, "Unknown id in check type / integration policy, ignored",
				"parameter", key, "id", id)
		}
	}
}
