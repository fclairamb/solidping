package regions

import (
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Region management from the dashboard (spec 2026-12-14-01): an org admin sets
// the org's default regions, a super admin edits the cloud region list and the
// system default regions. Both used to be reachable only by writing the
// parameters by hand.

// EnvRegions is the env var that seeds the `regions` system parameter at every
// boot (see app.SeedRegionsFromEnv). When it is set, an edit made over the API
// lasts only until the next restart, and the dashboard says so.
const EnvRegions = "SP_REGIONS"

var (
	// ErrUnknownRegion is returned when a default region names neither a cloud
	// region nor one of the org's private locations.
	ErrUnknownRegion = errors.New("unknown region")
	// ErrInvalidCloudRegionSlug is returned for a malformed cloud region slug.
	ErrInvalidCloudRegionSlug = errors.New(
		"region slug must be 1-63 chars: lowercase letters, digits, '.', '_' and '-', starting with a letter or digit",
	)
	// ErrDuplicateRegionSlug is returned when the cloud region list names a slug twice.
	ErrDuplicateRegionSlug = errors.New("duplicate region slug")
	// ErrNoRegions is returned when the cloud region list would be empty.
	ErrNoRegions = errors.New("at least one region is required")
)

// cloudRegionSlugRe validates a cloud region slug. It never allows the
// reserved private prefix `@`, nor the `/` of the legacy private spelling.
var cloudRegionSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// ValidateCloudRegionSlug checks a cloud region slug.
func ValidateCloudRegionSlug(slug string) error {
	if !cloudRegionSlugRe.MatchString(slug) {
		return fmt.Errorf("%w: %q", ErrInvalidCloudRegionSlug, slug)
	}

	return nil
}

// ManagedByEnv reports whether SP_REGIONS pins the cloud region list:
// the server rewrites the parameter from it at every boot.
func ManagedByEnv() bool {
	return strings.TrimSpace(os.Getenv(EnvRegions)) != ""
}

// InheritedDefaultRegions is what an org without default regions of its own
// gets: the system default regions, else every cloud region.
func (s *Service) InheritedDefaultRegions(ctx context.Context) ([]string, error) {
	systemDefaults, err := s.getSystemDefaultRegions(ctx)
	if err != nil {
		return nil, err
	}

	if len(systemDefaults) > 0 {
		return systemDefaults, nil
	}

	defs, err := s.GetGlobalRegions(ctx)
	if err != nil {
		return nil, err
	}

	slugs := make([]string, len(defs))
	for i := range defs {
		slugs[i] = defs[i].Slug
	}

	return slugs, nil
}

// SetOrgDefaultRegions stores the org's default regions. An empty list deletes
// them, so the org inherits the system default again. Every region must be a
// cloud region or one of the org's private locations (`@slug`).
func (s *Service) SetOrgDefaultRegions(ctx context.Context, orgUID string, slugs []string) ([]string, error) {
	if len(slugs) == 0 {
		if err := s.db.DeleteOrgParameter(ctx, orgUID, ParamDefaultRegions); err != nil {
			return nil, fmt.Errorf("failed to clear org default regions: %w", err)
		}

		return nil, nil
	}

	normalized, err := s.NormalizeRegionsForOrg(ctx, orgUID, slugs)
	if err != nil {
		return nil, err
	}

	known, err := s.knownOrgRegions(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	for _, slug := range normalized {
		if _, ok := known[slug]; !ok {
			return nil, fmt.Errorf("%w: %q", ErrUnknownRegion, slug)
		}
	}

	if err := s.db.SetOrgParameter(ctx, orgUID, ParamDefaultRegions, normalized, false); err != nil {
		return nil, fmt.Errorf("failed to store org default regions: %w", err)
	}

	return normalized, nil
}

// knownOrgRegions is the set of regions an org may name: every cloud region
// and the org's own private locations, under their `@slug` spelling.
func (s *Service) knownOrgRegions(ctx context.Context, orgUID string) (map[string]struct{}, error) {
	defs, err := s.GetGlobalRegions(ctx)
	if err != nil {
		return nil, err
	}

	private, err := s.GetOrgCustomRegions(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	known := make(map[string]struct{}, len(defs)+len(private))
	for i := range defs {
		known[defs[i].Slug] = struct{}{}
	}

	for i := range private {
		known[PrivateRegionSlug(private[i].Slug)] = struct{}{}
	}

	return known, nil
}

// NormalizeGlobalRegions validates and cleans a cloud region list: trimmed,
// well-formed and unique slugs, a name for every region (the slug when none
// is given), and no derived capabilities.
func NormalizeGlobalRegions(defs []RegionDefinition) ([]RegionDefinition, error) {
	if len(defs) == 0 {
		return nil, ErrNoRegions
	}

	out := make([]RegionDefinition, 0, len(defs))
	seen := make(map[string]struct{}, len(defs))

	for i := range defs {
		slug := strings.TrimSpace(defs[i].Slug)
		if err := ValidateCloudRegionSlug(slug); err != nil {
			return nil, err
		}

		if _, dup := seen[slug]; dup {
			return nil, fmt.Errorf("%w: %q", ErrDuplicateRegionSlug, slug)
		}

		seen[slug] = struct{}{}

		name := strings.TrimSpace(defs[i].Name)
		if name == "" {
			name = slug
		}

		// Capabilities are derived from live workers on every read: never stored.
		out = append(out, RegionDefinition{
			Slug:  slug,
			Emoji: strings.TrimSpace(defs[i].Emoji),
			Name:  name,
		})
	}

	return out, nil
}

// SetGlobalRegions stores the cloud region list and the system default
// regions. defaults must name regions of the list; an empty defaults deletes
// the parameter, so orgs without their own default get every region. The list
// must already have gone through NormalizeGlobalRegions.
func (s *Service) SetGlobalRegions(ctx context.Context, defs []RegionDefinition, defaults []string) error {
	declared := make(map[string]struct{}, len(defs))
	for i := range defs {
		declared[defs[i].Slug] = struct{}{}
	}

	cleanDefaults := make([]string, 0, len(defaults))
	seen := make(map[string]struct{}, len(defaults))

	for _, slug := range defaults {
		if _, ok := declared[slug]; !ok {
			return fmt.Errorf("%w: %q", ErrUnknownRegion, slug)
		}

		if _, dup := seen[slug]; dup {
			continue
		}

		seen[slug] = struct{}{}
		cleanDefaults = append(cleanDefaults, slug)
	}

	if err := s.db.SetSystemParameter(ctx, ParamRegions, defs, false); err != nil {
		return fmt.Errorf("failed to store regions: %w", err)
	}

	if len(cleanDefaults) == 0 {
		if err := s.db.DeleteSystemParameter(ctx, ParamDefaultRegions); err != nil {
			return fmt.Errorf("failed to clear system default regions: %w", err)
		}

		return nil
	}

	if err := s.db.SetSystemParameter(ctx, ParamDefaultRegions, cleanDefaults, false); err != nil {
		return fmt.Errorf("failed to store system default regions: %w", err)
	}

	return nil
}
