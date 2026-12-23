package regions

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/checkjobsvc"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Capability names. A map key rather than a struct field so the next capability
// is purely additive on the wire (spec 2026-08-15-11 non-goals).
//
// The names themselves live on the model, because they are the values stored
// verbatim in workers.capabilities and a producer must be able to name one
// without importing this package. Re-exported here unchanged: these are the
// keys of the public regions API response.
const (
	// CapabilityIPv4 reports whether checks pinned to `ipVersion: ipv4` can
	// actually leave this region.
	CapabilityIPv4 = models.CapabilityIPv4
	// CapabilityIPv6 reports whether checks pinned to `ipVersion: ipv6` can
	// actually leave this region.
	CapabilityIPv6 = models.CapabilityIPv6
	// CapabilityBrowser reports whether `browser` checks can actually run in
	// this region — i.e. whether its live workers have a Chrome to drive
	// (spec 2026-08-19-03).
	CapabilityBrowser = models.CapabilityBrowser
	// CapabilityDiscovery reports whether an agent of this private region runs
	// LAN discovery chunks (spec 2026-10-22-04).
	CapabilityDiscovery = models.CapabilityDiscovery
	// CapabilityCheckDiscovery reports whether an agent of this private region
	// runs the listings of checks with discovery on (spec 2026-12-19-02).
	CapabilityCheckDiscovery = models.CapabilityCheckDiscovery
	// CapabilityICMP reports whether `icmp` checks can actually run in this
	// region, i.e. whether its live workers can open an ICMP socket (spec
	// 2026-10-28-06).
	CapabilityICMP = models.CapabilityICMP
)

// Capability values. THREE states, deliberately — not a boolean.
//
// "unknown" is a real answer (no live worker, or none reporting yet), and
// collapsing it to "no" is exactly the lie this feature exists to stop telling:
// it would paint every region served by an agent predating the capability
// report as IPv6-incapable, and users would avoid regions that work fine.
const (
	// CapabilityYes means at least one live worker in the region reports the
	// family.
	CapabilityYes = "yes"
	// CapabilityNo means live workers reported, and none of them has the family.
	CapabilityNo = "no"
	// CapabilityUnknown means nothing live has reported: no live worker at all,
	// or only workers that do not report the capability.
	CapabilityUnknown = "unknown"
)

// WorkerLivenessWindow is how recently a worker must have checked in for its
// self-reported capability to still count. The in-process worker beats every
// 50s and a connected agent refreshes its row on claim frames at the same
// cadence, so this leaves several missed beats of slack before a region stops
// advertising what a departed worker used to provide.
const WorkerLivenessWindow = 5 * time.Minute

// aggregate folds a set of workers into the region's advertised verdict for one
// capability name.
//
// ANY, NOT ALL: a job lands on exactly one worker, so a single live worker with
// the capability makes such a check in this region succeed. Requiring all of
// them would under-advertise a region that works.
//
// Workers reporting nothing (a NULL set) contribute nothing in either
// direction — they can neither create a "yes" nor turn an otherwise-unreported
// region into a "no". A worker that reported a set WITHOUT this name is a real
// "no": a non-nil set is closed.
func aggregate(workers []*models.Worker, name string) string {
	reported := false

	for _, worker := range workers {
		switch worker.Capability(name) {
		case models.CapabilityStatePresent:
			return CapabilityYes
		case models.CapabilityStateAbsent:
			reported = true
		case models.CapabilityStateUnknown:
		}
	}

	if reported {
		return CapabilityNo
	}

	return CapabilityUnknown
}

// reportsAll reports whether a worker reports every capability.
func reportsAll(worker *models.Worker, capabilities []string) bool {
	for _, capability := range capabilities {
		if worker.Capability(capability) != models.CapabilityStatePresent {
			return false
		}
	}

	return true
}

// aggregatedCapabilities is every capability the region layer publishes a
// verdict for. Adding one is a pure string addition — no migration, no column,
// no new aggregation function.
var aggregatedCapabilities = []string{ //nolint:gochecknoglobals // the published capability registry
	CapabilityIPv4,
	CapabilityIPv6,
	CapabilityBrowser,
	CapabilityICMP,
}

// CapabilityCrawl is reported by a worker running the website crawl executor
// (crawltask.Capability, spec 2026-10-22-03).
const CapabilityCrawl = "crawl"

// taskCapabilities are the worker-task executor capabilities (spec
// 2026-10-22-02), aggregated like the names above. A system agent never runs
// worker tasks (the task routes refuse it), so its report never counts for them: the agent socket strips them
// before storing it (StripTaskCapabilities).
//
//nolint:gochecknoglobals // the published task capability registry
var taskCapabilities = []string{CapabilityCrawl, CapabilityDiscovery, CapabilityCheckDiscovery}

// StripTaskCapabilities removes the worker-task capabilities from a reported
// set. A nil ("unknown") set stays nil.
func StripTaskCapabilities(capabilities []string) []string {
	return stripCapabilities(capabilities, taskCapabilities)
}

func stripCapabilities(capabilities, names []string) []string {
	if capabilities == nil || len(names) == 0 {
		return capabilities
	}

	out := make([]string, 0, len(capabilities))

	for _, name := range capabilities {
		if !slices.Contains(names, name) {
			out = append(out, name)
		}
	}

	return out
}

// capabilitiesFor renders the capability map for a worker set: the published
// capabilities, plus one entry per plugin check type this server loaded (a
// worker advertises the plugin types it can run, spec 2026-10-17-05 §17), plus
// the extra capability names the caller asks about (an org's agent-reported
// plugin types, which only that org may see).
func (s *Service) capabilitiesFor(workers []*models.Worker, extra []string, checkTypes bool) map[string]string {
	out := make(map[string]string, len(aggregatedCapabilities)+len(s.taskCaps))
	for _, name := range aggregatedCapabilities {
		out[name] = aggregate(workers, name)
	}

	for _, name := range s.taskCaps {
		out[name] = aggregate(workers, name)
	}

	metas := checkerdef.ListCheckTypeMetas()
	for i := range metas {
		if metas[i].Plugin != nil {
			out[string(metas[i].Type)] = aggregate(workers, string(metas[i].Type))
		}
	}

	// Private locations only: their agents are customer-run and drift from the
	// server's version. A cloud region runs the server's own build.
	if checkTypes {
		for _, checkType := range checkerdef.ListCheckTypes(nil) {
			out[models.CheckTypeCapability(string(checkType))] = aggregateCheckType(workers, string(checkType))
		}
	}

	for _, name := range extra {
		out[name] = aggregate(workers, name)
	}

	return out
}

// aggregateCheckType is the region's verdict for one built-in check type
// (`check-type-<type>`). A worker that reports at least one `check-type-*` is
// authoritative. A worker reporting a set with none is a legacy agent, which
// the claim treats as running exactly checkjobsvc.LegacyCheckTypes, unless the
// set comes from the agent's description. A worker
// reporting nothing (nil) is "unknown", as everywhere else.
func aggregateCheckType(workers []*models.Worker, checkType string) string {
	name := models.CheckTypeCapability(checkType)
	reported := false

	for _, worker := range workers {
		if worker.Capabilities == nil {
			continue
		}

		reported = true

		if slices.Contains(worker.Capabilities, name) {
			return CapabilityYes
		}

		legacy := !worker.Described && !hasCheckTypeCapability(worker.Capabilities)
		if legacy && slices.Contains(checkjobsvc.LegacyCheckTypes(), checkType) {
			return CapabilityYes
		}
	}

	if reported {
		return CapabilityNo
	}

	return CapabilityUnknown
}

func hasCheckTypeCapability(capabilities []string) bool {
	return slices.ContainsFunc(capabilities, func(name string) bool {
		return strings.HasPrefix(name, models.CheckTypeCapabilityPrefix)
	})
}

// liveWorkers loads every worker that has checked in inside its liveness
// window. One query serves both the cloud and the private aggregation below;
// the table holds one row per executor, so this is small by construction.
func (s *Service) liveWorkers(ctx context.Context) ([]*models.Worker, error) {
	return LiveWorkers(ctx, s.db, time.Now())
}

// AnnotateGlobalCapabilities fills in Capabilities on cloud region definitions,
// in place.
//
// Cloud regions are hierarchical: a worker in "eu-west-1" serves jobs tagged
// "eu", so membership uses the same MatchesRegion the claim path uses rather
// than string equality. Workers carrying the reserved private prefix are
// skipped — a cloud region must never inherit a private location's capability
// (ValidateWorkerRegion already forbids such a worker, so this is belt and
// braces).
func (s *Service) AnnotateGlobalCapabilities(ctx context.Context, defs []RegionDefinition) error {
	return s.annotateGlobal(ctx, defs, nil)
}

func (s *Service) annotateGlobal(ctx context.Context, defs []RegionDefinition, extra []string) error {
	if len(defs) == 0 {
		return nil
	}

	workers, err := s.liveWorkers(ctx)
	if err != nil {
		return err
	}

	for i := range defs {
		matched := make([]*models.Worker, 0, len(workers))

		for _, worker := range workers {
			if worker.Region == nil || IsPrivateRegion(*worker.Region) {
				continue
			}

			if MatchesRegion(*worker.Region, defs[i].Slug) {
				matched = append(matched, worker)
			}
		}

		defs[i].Capabilities = s.capabilitiesFor(matched, extra, false)
	}

	return nil
}

// AnnotatePrivateCapabilities fills in Capabilities on one organization's
// private-location definitions (raw, un-namespaced slugs), in place.
//
// ORG SCOPING IS THE WHOLE POINT HERE. `@aws-paris` is only unique within an
// org (wiki/conventions/regions.md), and the workers table carries no
// organization_uid — an org agent's worker row does not even carry the region,
// it is NULL by design. So membership is resolved the only way that is
// org-safe: through the agents table, which is filtered by organization_uid AND
// the exact private region string, and then mapped to worker rows by the
// deterministic agent worker slug. Matching on the region column instead would
// silently pool two organizations' identically-named locations.
func (s *Service) AnnotatePrivateCapabilities(
	ctx context.Context, orgUID string, defs []RegionDefinition,
) error {
	return s.annotatePrivate(ctx, orgUID, defs, nil)
}

func (s *Service) annotatePrivate(
	ctx context.Context, orgUID string, defs []RegionDefinition, extra []string,
) error {
	if len(defs) == 0 {
		return nil
	}

	workers, err := s.liveWorkers(ctx)
	if err != nil {
		return err
	}

	now := time.Now()
	bySlug := make(map[string]*models.Worker, len(workers))
	for _, worker := range workers {
		bySlug[worker.Slug] = worker
	}

	for i := range defs {
		region := PrivateRegionSlug(defs[i].Slug)

		orgAgents, listErr := s.db.ListActiveAgentsByRegion(ctx, orgUID, region)
		if listErr != nil {
			return fmt.Errorf("failed to list agents for %q: %w", region, listErr)
		}

		matched := make([]*models.Worker, 0, len(orgAgents))

		for _, agent := range orgAgents {
			// An agent that described itself: that is the answer.
			if agent.Description != nil {
				if IsAgentLive(agent.Status, agent.LastSeenAt, agent.MaxIdleSeconds(), now) {
					matched = append(matched, &models.Worker{
						Capabilities: agent.Description.CapabilitySet(), Described: true,
					})
				}

				continue
			}

			if worker, ok := bySlug[agents.WorkerSlug(agent.UID)]; ok {
				matched = append(matched, worker)
			}
		}

		defs[i].Capabilities = s.capabilitiesFor(matched, extra, true)
	}

	return nil
}

// CapabilityIndex returns every region an organization can target — cloud
// regions plus its own private locations — annotated with capabilities and
// keyed by the slug actually stored on a check (`@<slug>` for a private
// location). It is the lookup the check-validation warning uses.
//
// An org with no access to another org's private locations simply never sees
// them here: the private half comes from this org's `custom_regions` and is
// resolved through this org's agents.
//
// extra names further capabilities to aggregate, such as a plugin type one of
// the org's agents reported (spec 2026-10-17-05 §17): the server did not load
// it, so the published set does not cover it.
func (s *Service) CapabilityIndex(
	ctx context.Context, orgUID string, extra ...string,
) (map[string]RegionDefinition, error) {
	globalDefs, err := s.GetGlobalRegions(ctx)
	if err != nil {
		return nil, err
	}

	if capErr := s.annotateGlobal(ctx, globalDefs, extra); capErr != nil {
		return nil, capErr
	}

	privateDefs, err := s.GetOrgCustomRegions(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	if capErr := s.annotatePrivate(ctx, orgUID, privateDefs, extra); capErr != nil {
		return nil, capErr
	}

	// No capacity hint: a length sum in a make is what a size-overflow scan
	// flags, and both lists are a handful of regions.
	index := make(map[string]RegionDefinition)

	for i := range globalDefs {
		index[globalDefs[i].Slug] = globalDefs[i]
	}

	for i := range privateDefs {
		def := privateDefs[i]
		def.Slug = PrivateRegionSlug(def.Slug)
		index[def.Slug] = def
	}

	return index, nil
}

// CapabilityFor reads one verdict off a definition, defaulting to "unknown" for
// a definition nobody annotated or a capability nobody published. Callers must
// treat the absence of an answer as unknown, never as "no".
func (d RegionDefinition) CapabilityFor(name string) string {
	if d.Capabilities == nil {
		return CapabilityUnknown
	}

	if value, ok := d.Capabilities[name]; ok && value != "" {
		return value
	}

	return CapabilityUnknown
}

// IPv4Capability reads the IPv4 verdict off a definition.
func (d RegionDefinition) IPv4Capability() string {
	return d.CapabilityFor(CapabilityIPv4)
}

// IPv6Capability reads the IPv6 verdict off a definition.
func (d RegionDefinition) IPv6Capability() string {
	return d.CapabilityFor(CapabilityIPv6)
}

// BrowserCapability reads the headless-Chrome verdict off a definition.
func (d RegionDefinition) BrowserCapability() string {
	return d.CapabilityFor(CapabilityBrowser)
}

// ICMPCapability reads the ICMP-socket verdict off a definition.
func (d RegionDefinition) ICMPCapability() string {
	return d.CapabilityFor(CapabilityICMP)
}

// HasLiveAgentWith reports whether the org's private region has a live,
// non-system agent whose worker reports every capability given (spec
// 2026-12-19-05: a LAN listing needs one reporting both CapabilityDiscovery
// and CapabilityCheckDiscovery). It is a hint taken at request time: the
// agent may still leave afterwards.
func (s *Service) HasLiveAgentWith(
	ctx context.Context, orgUID, region string, capabilities ...string,
) (bool, error) {
	orgAgents, err := s.db.ListActiveAgentsByRegion(ctx, orgUID, region)
	if err != nil {
		return false, fmt.Errorf("failed to list agents for %q: %w", region, err)
	}

	if len(orgAgents) == 0 {
		return false, nil
	}

	workers, err := s.liveWorkers(ctx)
	if err != nil {
		return false, err
	}

	bySlug := make(map[string]*models.Worker, len(workers))
	for _, worker := range workers {
		bySlug[worker.Slug] = worker
	}

	now := time.Now()

	for _, agent := range orgAgents {
		if agent.IsSystem() || !IsAgentLive(agent.Status, agent.LastSeenAt, agent.MaxIdleSeconds(), now) {
			continue
		}

		if worker, ok := bySlug[agents.WorkerSlug(agent.UID)]; ok && reportsAll(worker, capabilities) {
			return true, nil
		}
	}

	return false, nil
}
