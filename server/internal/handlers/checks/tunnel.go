package checks

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/regions"
)

// ErrTunnelInUse is returned when deleting a tunnel check (ssh or socks5) that
// other checks dial through. Deleting it would leave every dependent failing
// with a tunnel error on its next execution, so the API refuses with 409 and
// names the dependents — which is also how a user discovers the edge exists at
// all.
var ErrTunnelInUse = errors.New("check is used as a tunnel by other checks")

// ErrTunnelRegionNarrowed is returned when a tunnel check is edited in a way
// that would leave a dependent without a tunnel in one of its regions —
// removing a private region the dependent runs in, or going sealed-only while
// a cloud dependent relies on it. Rejected with 409 and the dependent labels
// so the user knows what to detach or re-region first.
var ErrTunnelRegionNarrowed = errors.New(
	"check is used as a tunnel; this change would leave dependents without a tunnel in their region")

// tunnelConfigField is the config field name reported on validation errors, so
// the dashboard can attach the message to the tunnel selector.
const tunnelConfigField = checkerdef.TunnelCheckUIDConfigKey

// tunnelSelfCtxKey carries the uid of the check being updated down to
// validateTunnelConfig, which needs it to refuse a route that loops back to
// the check itself. Create paths have no uid yet: nothing can reference a
// check that does not exist, so no cycle can go through it.
type tunnelSelfCtxKey struct{}

// withTunnelSelf marks ctx as validating an update of check uid.
func withTunnelSelf(ctx context.Context, uid string) context.Context {
	return context.WithValue(ctx, tunnelSelfCtxKey{}, uid)
}

func tunnelSelfFrom(ctx context.Context) string {
	uid, _ := ctx.Value(tunnelSelfCtxKey{}).(string)

	return uid
}

// validateTunnelConfig enforces every rule that makes a `tunnelCheckUid`
// reference legal. It runs on the EFFECTIVE (post-merge, post-normalize) config
// on both the create and the PATCH path — PATCH matters most: UpdateCheck never
// calls checker.Validate, so this is the only gate there.
//
// Rules (each maps to a settled design decision):
//   - the check's own type must declare SupportsTunnel — every TCP-dialing type
//     that routes its probe through the context dialer, ssh and socks5
//     included (they can be hops of a chain). UDP/ICMP types cannot: the
//     tunnels forward TCP only.
//   - every hop of the route (the referenced check, then its own
//     `tunnelCheckUid`, and so on) must exist in the SAME org and not be
//     deleted. The lookup is org-scoped, so a cross-org uid reads as "not found".
//   - every hop must be an `ssh` or a `socks5` check — the tunnel check is the
//     single home for the hop's credentials; there is no standalone tunnel
//     resource.
//   - an ssh hop must have `expected_fingerprint` set: host-key verification
//     is mandatory for tunnel use, since the tunnel carries the probe's traffic.
//   - the route must not loop (back to another hop or to the check being
//     saved) and must have at most tunnel.MaxHops hops — counted for this
//     check and, when it is itself a tunnel, for every check dialing through it.
//   - REGION RULES (spec 2026-07-18-07, decisions 1–2), for every hop: every
//     private region of the dependent must be one the hop is allocated to (so
//     its secrets are already sealed to that region's agents); and if the
//     dependent runs in any cloud region, the hop must be server-resolvable
//     there (not sealed-only).
func (s *Service) validateTunnelConfig(
	ctx context.Context, orgUID, checkType string, effective map[string]any, dependentRegions []string,
) error {
	tunnelCheckUID, ok := checkerdef.TunnelCheckUIDFrom(effective)
	if !ok {
		return nil
	}

	meta := checkerdef.GetCheckTypeMeta(checkerdef.CheckType(checkType))
	if meta == nil || !meta.SupportsTunnel {
		return checkerdef.NewConfigErrorf(
			tunnelConfigField, "check type %q cannot run through a tunnel", checkType,
		)
	}

	selfUID := tunnelSelfFrom(ctx)

	var seen []string
	if selfUID != "" {
		seen = []string{selfUID}
	}

	var hopErr error

	route, err := tunnel.WalkChain(tunnelCheckUID, seen, func(uid string) (string, error) {
		hop, reason := s.tunnelHop(ctx, orgUID, uid, dependentRegions)
		if reason != nil {
			hopErr = reason

			return "", reason
		}

		parent, _ := checkerdef.TunnelCheckUIDFrom(hop.Config)

		return parent, nil
	})
	if hopErr != nil {
		return hopErr
	}

	if err != nil {
		return checkerdef.NewConfigErrorf(tunnelConfigField, "%v", err)
	}

	// A tunnel check that other checks dial through lengthens THEIR routes.
	if selfUID != "" && tunnel.IsTunnelType(checkType) {
		levels, depthErr := s.tunnelDependentLevels(ctx, orgUID, selfUID)
		if depthErr != nil {
			return depthErr
		}

		// A check k levels above this one goes through k-1 hops above it,
		// this check, then this check's own route.
		if depth := len(levels); depth > 0 && depth+len(route) > tunnel.MaxHops {
			return checkerdef.NewConfigErrorf(tunnelConfigField,
				"%v: check %s, which dials through this check, would go through %d hops",
				tunnel.ErrTunnelTooDeep, checkLabel(levels[depth-1][0]), depth+len(route))
		}
	}

	return nil
}

// tunnelHop loads one hop of a route and returns the ConfigError naming why it
// cannot serve as a tunnel for a dependent in dependentRegions, if any.
func (s *Service) tunnelHop(
	ctx context.Context, orgUID, uid string, dependentRegions []string,
) (*models.Check, error) {
	hop, err := s.db.GetCheck(ctx, orgUID, uid)
	if err != nil || hop == nil {
		return nil, checkerdef.NewConfigErrorf(
			tunnelConfigField, "check %s does not exist in this organization", uid,
		)
	}

	if !tunnel.IsTunnelType(hop.Type) {
		return nil, checkerdef.NewConfigErrorf(
			tunnelConfigField, "check %s is a %q check, only ssh and socks5 checks can be used as a tunnel",
			uid, hop.Type,
		)
	}

	if hop.Type == string(checkerdef.CheckTypeSSH) {
		if fingerprint, _ := hop.Config["expected_fingerprint"].(string); fingerprint == "" {
			return nil, checkerdef.NewConfigErrorf(
				tunnelConfigField,
				"ssh check %s must set expected_fingerprint before it can be used as a tunnel",
				uid,
			)
		}
	}

	if reason := tunnelRegionViolation(hop, dependentRegions); reason != "" {
		return nil, checkerdef.NewConfigErrorf(tunnelConfigField, "%s", reason)
	}

	return hop, nil
}

// tunnelRegionViolation returns a human-readable reason (naming the region and
// the fix) when the tunnel check (ssh or socks5) cannot serve a dependent
// running in dependentRegions, or "" when the pair is region-compatible.
//
// Two rules, both settled in the spec's Decisions:
//   - decision 1: every PRIVATE region (`@…`) the dependent runs in must be a
//     region the SSH check is itself allocated to. That is what guarantees the
//     SSH check's secrets are already sealed to that region's agents, so the
//     server ships the sealed envelope verbatim and never re-seals anything.
//   - decision 2: if the dependent runs in any CLOUD region, the SSH check must
//     be server-resolvable there — i.e. not sealed-only. A sealed-only SSH
//     check (allocated exclusively to private regions; config_private NULL) can
//     never be opened by the server for the cloud dispatch path.
func tunnelRegionViolation(tunnelCheck *models.Check, dependentRegions []string) string {
	tunnelRegions := make(map[string]struct{}, len(tunnelCheck.Regions))
	for _, region := range tunnelCheck.Regions {
		tunnelRegions[region] = struct{}{}
	}

	hasCloud := false

	for _, region := range dependentRegions {
		if !regions.IsPrivateRegion(region) {
			hasCloud = true

			continue
		}

		if _, covered := tunnelRegions[region]; !covered {
			return fmt.Sprintf(
				"%s check %s must be allocated to region %s to be used as a tunnel there",
				tunnelCheck.Type, checkLabel(tunnelCheck), regionDisplay(region),
			)
		}
	}

	if hasCloud && isSealedOnly(tunnelCheck) {
		return fmt.Sprintf(
			"%[1]s check %[2]s stores its credentials sealed to private-region agents only, so it "+
				"cannot be used as a tunnel by a check that runs in a cloud region — give the %[1]s "+
				"check a matching cloud region, or restrict this check to the %[1]s check's private regions",
			tunnelCheck.Type, checkLabel(tunnelCheck),
		)
	}

	return ""
}

// isSealedOnly reports whether an SSH check stores its secrets sealed to
// private-region agents only (config_sealed set, config_private NULL) — the
// state in which the server cannot resolve the tunnel for a cloud dispatch.
func isSealedOnly(check *models.Check) bool {
	sealed := check.ConfigSealed != nil && *check.ConfigSealed != ""
	private := check.ConfigPrivate != nil && *check.ConfigPrivate != ""

	return sealed && !private
}

// assertNotUsedAsTunnel blocks deletion of a tunnel check (ssh or socks5) that
// other checks tunnel through, naming them so the user knows what to detach
// first.
func (s *Service) assertNotUsedAsTunnel(ctx context.Context, check *models.Check) error {
	if !tunnel.IsTunnelType(check.Type) {
		return nil
	}

	dependents, err := s.db.ListChecksByTunnelCheckUID(ctx, check.OrganizationUID, check.UID)
	if err != nil {
		return fmt.Errorf("failed to list tunnel dependents: %w", err)
	}

	if len(dependents) == 0 {
		return nil
	}

	return fmt.Errorf("%w: %s", ErrTunnelInUse, strings.Join(dependentLabels(dependents), ", "))
}

// assertTunnelRegionsStillCover guards a region-narrowing (or going-sealed-only)
// update of an SSH check that is used as a tunnel: after the update takes
// effect, every dependent must still be region-compatible with it. It re-runs
// the same region rules validateTunnelConfig applies to a dependent, but from
// the SSH check's side, against the post-update `check` state (its new regions
// and new sealed-status). Any dependent left stranded → reject naming it.
//
// check must already carry the regions and sealing state it will have AFTER the
// update (the UpdateCheck flow resolves regions and re-seals before calling
// this), so a removed private region or a freshly sealed-only check is caught.
func (s *Service) assertTunnelRegionsStillCover(ctx context.Context, check *models.Check) error {
	if !tunnel.IsTunnelType(check.Type) {
		return nil
	}

	// Every check whose route goes through this one, directly or through
	// other hops of a chain, depends on its regions.
	levels, err := s.tunnelDependentLevels(ctx, check.OrganizationUID, check.UID)
	if err != nil {
		return err
	}

	var dependents []*models.Check
	for _, level := range levels {
		dependents = append(dependents, level...)
	}

	stranded := make([]string, 0, len(dependents))

	for _, dependent := range dependents {
		if tunnelRegionViolation(check, dependent.Regions) != "" {
			stranded = append(stranded, checkLabel(dependent))
		}
	}

	if len(stranded) == 0 {
		return nil
	}

	return fmt.Errorf("%w: %s", ErrTunnelRegionNarrowed, strings.Join(stranded, ", "))
}

// tunnelDependentLevels lists the checks dialing through uid, level by level:
// [0] its direct dependents, [1] the checks dialing through those, and so on,
// bounded past tunnel.MaxHops levels.
func (s *Service) tunnelDependentLevels(ctx context.Context, orgUID, uid string) ([][]*models.Check, error) {
	visited := map[string]bool{uid: true}
	frontier := []string{uid}

	var levels [][]*models.Check

	for len(frontier) > 0 && len(levels) <= tunnel.MaxHops {
		var level []*models.Check

		for _, current := range frontier {
			dependents, err := s.db.ListChecksByTunnelCheckUID(ctx, orgUID, current)
			if err != nil {
				return nil, fmt.Errorf("failed to list tunnel dependents: %w", err)
			}

			for _, dependent := range dependents {
				if !visited[dependent.UID] {
					visited[dependent.UID] = true
					level = append(level, dependent)
				}
			}
		}

		if len(level) == 0 {
			break
		}

		levels = append(levels, level)
		frontier = frontier[:0]

		for _, dependent := range level {
			frontier = append(frontier, dependent.UID)
		}
	}

	return levels, nil
}

// dependentLabels renders dependents by slug (falling back to uid for the
// slug-less edge case).
func dependentLabels(checks []*models.Check) []string {
	labels := make([]string, 0, len(checks))

	for _, check := range checks {
		labels = append(labels, checkLabel(check))
	}

	return labels
}

// checkLabel is the best human label for a check in an error message: slug,
// falling back to uid for the slug-less edge case.
func checkLabel(check *models.Check) string {
	if check.Slug != nil && *check.Slug != "" {
		return *check.Slug
	}

	return check.UID
}

// regionDisplay renders a region for an error message. Private regions are
// stored org-relatively (`@<slug>`) and cloud regions verbatim, so both are
// already display-ready; the legacy fully-qualified `@<org>/<slug>` spelling is
// still folded down here so a row migration 012 has not reached (or an operator
// hand-edit) never leaks another org's slug into a user-facing message.
func regionDisplay(region string) string {
	if _, slug, ok := regions.ParseLegacyPrivateRegion(region); ok {
		return regions.PrivateRegionSlug(slug)
	}

	return region
}
