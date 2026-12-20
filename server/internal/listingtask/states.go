package listingtask

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/discovery"
	"github.com/fclairamb/solidping/server/internal/workertasks"
)

// StateRegions are the regions a check lists from: one per check_jobs row, ""
// for a check without a region.
func StateRegions(check *models.Check) []string {
	regions := check.JobRegions()
	if len(regions) == 0 {
		return []string{""}
	}

	return append([]string(nil), regions...)
}

// Listing reports whether a check lists what its target holds: enabled, and
// its discovery on.
func Listing(check *models.Check) bool {
	if check == nil || !check.Enabled {
		return false
	}

	settings, err := checkerdef.DiscoverySettingsFrom(check.Config)

	return err == nil && settings.Enabled
}

// SyncStates makes the check_discovery_states rows of a check match it: one
// per region while it lists, none otherwise. The checks service calls it
// where it reconciles the check_jobs rows of a check.
func SyncStates(ctx context.Context, idb bun.IDB, check *models.Check) error {
	if !Listing(check) {
		if _, err := idb.NewDelete().Model((*models.CheckDiscoveryState)(nil)).
			Where("check_uid = ?", check.UID).
			Exec(ctx); err != nil {
			return fmt.Errorf("delete listing states: %w", err)
		}

		return nil
	}

	regions := StateRegions(check)

	if _, err := idb.NewDelete().Model((*models.CheckDiscoveryState)(nil)).
		Where("check_uid = ?", check.UID).
		Where("region NOT IN (?)", bun.List(regions)).
		Exec(ctx); err != nil {
		return fmt.Errorf("delete listing states of removed regions: %w", err)
	}

	for _, region := range regions {
		state := models.NewCheckDiscoveryState(check.OrganizationUID, check.UID, region)

		if _, err := idb.NewInsert().Model(state).
			On("CONFLICT (check_uid, region) DO NOTHING").
			Exec(ctx); err != nil {
			return fmt.Errorf("create listing state: %w", err)
		}
	}

	return nil
}

// Canceler cancels worker tasks (workertasks.Service).
type Canceler interface {
	Cancel(ctx context.Context, filter workertasks.CancelFilter) (int, error)
}

// DiscoveryOn reports whether a config has discovery on.
func DiscoveryOn(config map[string]any) bool {
	settings, err := checkerdef.DiscoverySettingsFrom(config)

	return err == nil && settings.Enabled
}

// OffLifecycle applies the lifecycle of a check whose discovery was turned
// off (spec 2026-12-19-02, section 12): its active listing is canceled, its
// unpromoted and undismissed rows go, the gone flags of its promoted rows are
// cleared.
func OffLifecycle(ctx context.Context, idb bun.IDB, tasks Canceler, checkUID string) error {
	if tasks != nil {
		if _, err := tasks.Cancel(ctx, workertasks.CancelFilter{CheckUID: checkUID, Kind: Kind}); err != nil {
			return err
		}
	}

	return discovery.ReleaseSource(ctx, idb, checkUID)
}
