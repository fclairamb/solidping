package checks

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/regions"
)

// ErrRegionInUse is returned when an edit of the cloud region list removes a
// region that checks, jobs or live workers still depend on.
var ErrRegionInUse = errors.New("region still in use")

// RegionConfig is the body of GET and PUT /api/v1/system/regions (spec
// 2026-12-14-01): the cloud region list and the system default regions.
type RegionConfig struct {
	Regions []regions.RegionDefinition `json:"regions"`
	// DefaultRegions is what an org without default regions of its own runs a
	// new check from. Empty means every region.
	DefaultRegions []string `json:"defaultRegions"`
	// ManagedByEnv is true when SP_REGIONS is set: the server rewrites the
	// region list from it at every boot, so an edit lasts until the next
	// restart. Ignored on PUT.
	ManagedByEnv bool `json:"managedByEnv"`
}

// GetRegionConfig reads the cloud region list and the system default regions.
func (s *Service) GetRegionConfig(ctx context.Context) (*RegionConfig, error) {
	defs, err := s.regions.GetGlobalRegions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read regions: %w", err)
	}

	defaults, err := s.regions.SystemDefaultRegions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read system default regions: %w", err)
	}

	if defaults == nil {
		defaults = []string{}
	}

	stored := make([]regions.RegionDefinition, len(defs))
	for i := range defs {
		stored[i] = regions.RegionDefinition{Slug: defs[i].Slug, Emoji: defs[i].Emoji, Name: defs[i].Name}
	}

	return &RegionConfig{
		Regions:        stored,
		DefaultRegions: defaults,
		ManagedByEnv:   regions.ManagedByEnv(),
	}, nil
}

// SetRegionConfig replaces the cloud region list and the system default
// regions. A region can be added, renamed (its name or emoji) or removed; a
// removal is refused while a check names the region, a job is pinned to it or
// a live worker serves it, because each of those would be stranded. Moving
// them is POST /system/regions/migrate's job.
func (s *Service) SetRegionConfig(ctx context.Context, req *RegionConfig) (*RegionConfig, error) {
	defs, err := regions.NormalizeGlobalRegions(req.Regions)
	if err != nil {
		return nil, err
	}

	current, err := s.regions.GetGlobalRegions(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read regions: %w", err)
	}

	kept := make(map[string]struct{}, len(defs))
	for i := range defs {
		kept[defs[i].Slug] = struct{}{}
	}

	removed := make(map[string]struct{})

	for i := range current {
		if _, ok := kept[current[i].Slug]; !ok {
			removed[current[i].Slug] = struct{}{}
		}
	}

	if len(removed) > 0 {
		if inUseErr := s.checkRegionsUnused(ctx, removed); inUseErr != nil {
			return nil, inUseErr
		}
	}

	if setErr := s.regions.SetGlobalRegions(ctx, defs, req.DefaultRegions); setErr != nil {
		return nil, setErr
	}

	return s.GetRegionConfig(ctx)
}

// checkRegionsUnused fails with ErrRegionInUse when anything still depends on
// one of the regions about to be removed.
func (s *Service) checkRegionsUnused(ctx context.Context, removed map[string]struct{}) error {
	report, err := s.RegionHealth(ctx)
	if err != nil {
		return fmt.Errorf("failed to read region usage: %w", err)
	}

	var problems []string

	for i := range report.Regions {
		row := &report.Regions[i]
		if row.IsPrivate() {
			continue
		}

		if _, ok := removed[row.Slug]; !ok {
			continue
		}

		if row.ChecksReferencing == 0 && row.Jobs == 0 && row.LiveWorkers == 0 {
			continue
		}

		problems = append(problems, fmt.Sprintf("%s (checks: %d, jobs: %d, live workers: %d)",
			row.Slug, row.ChecksReferencing, row.Jobs, row.LiveWorkers))
	}

	if len(problems) > 0 {
		return fmt.Errorf("%w: %s", ErrRegionInUse, strings.Join(problems, "; "))
	}

	return nil
}
