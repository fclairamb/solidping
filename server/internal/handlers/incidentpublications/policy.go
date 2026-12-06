package incidentpublications

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// eligiblePage is one status page that should publish a given incident, with
// the resolved policy already applied.
type eligiblePage struct {
	page *models.StatusPage
	// publicName is the resource's public display name on that page — the ONLY
	// incident-derived string that reaches a public field.
	publicName string
}

// OnIncidentOpened is the auto-publish trigger. It runs after an incident
// opens (create, reopen, group create, group reopen) and decides, per status
// page, whether and when the incident becomes public.
//
// It is deliberately best-effort and never returns an error to the incident
// state machine: a status page that failed to publish is a missing
// announcement; an incident that failed to open is an outage nobody is paged
// for.
func (s *Service) OnIncidentOpened(ctx context.Context, incident *models.Incident) {
	if incident == nil {
		return
	}

	pages := s.eligiblePages(ctx, incident)
	now := s.clock.Now()

	if len(pages) == 0 {
		// Worth a line: "my outage never reached the status page" is the single
		// most likely support question this feature will generate, and the
		// answer is almost always one of the policy skips.
		s.logger.DebugContext(ctx, "auto-publish: no eligible status pages for incident",
			"incidentUid", incident.UID, "checkUid", incident.CheckUID,
			"pagingSuppressed", incident.PagingSuppressed)

		return
	}

	for _, target := range pages {
		delay := time.Duration(target.page.AutoPublishDelaySeconds) * time.Second

		// Delay 0 is legal and means "publish immediately" — the operator has
		// explicitly said they want no debounce.
		if delay <= 0 || s.scheduler == nil {
			if err := s.AutoPublish(ctx, incident.OrganizationUID, incident.UID, target.page.UID); err != nil {
				s.logger.WarnContext(ctx, "auto-publish failed",
					"incidentUid", incident.UID, "statusPageUid", target.page.UID, "error", err)
			}

			continue
		}

		if err := s.scheduler.SchedulePublish(
			ctx, incident.OrganizationUID, incident.UID, target.page.UID, now.Add(delay),
		); err != nil {
			s.logger.WarnContext(ctx, "failed to schedule auto-publish",
				"incidentUid", incident.UID, "statusPageUid", target.page.UID, "error", err)
		}
	}
}

// eligiblePages resolves every status page that should publish this incident.
// The three skips are the whole policy:
//
//   - auto_publish resolves to false (resource override wins over the page);
//   - the incident is paging_suppressed — it is rolled up under a parent, and
//     the PARENT publishes; a member never does, or one outage would produce a
//     wall of public incidents;
//   - the check is inside an active maintenance window — planned work is not an
//     incident, and announcing it as one is worse than saying nothing.
func (s *Service) eligiblePages(ctx context.Context, incident *models.Incident) []eligiblePage {
	if incident.PagingSuppressed {
		return nil
	}

	if s.checkInMaintenance(ctx, incident.CheckUID) {
		return nil
	}

	// The group comes from the CHECK, not from incidents.check_group_uid — that
	// column is NULL on every per-check incident, and reading it would make a
	// status page that displays a group as ONE resource silently stop
	// publishing outages for the checks behind it (spec 2026-08-24-14).
	targets, err := s.db.ListStatusPageTargetsForCheck(ctx, incident.CheckUID, s.incidentGroupUID(ctx, incident))
	if err != nil {
		s.logger.WarnContext(ctx, "auto-publish: failed to resolve status page targets",
			"checkUid", incident.CheckUID, "error", err)

		return nil
	}

	seen := make(map[string]struct{}, len(targets))
	out := make([]eligiblePage, 0, len(targets))

	for _, target := range targets {
		if _, dup := seen[target.PageUID]; dup {
			continue
		}

		page := s.pageForTarget(ctx, incident, target)
		if page == nil {
			continue
		}

		seen[target.PageUID] = struct{}{}

		name := ""
		if target.ResourcePublicName != nil {
			name = *target.ResourcePublicName
		}

		out = append(out, eligiblePage{page: page, publicName: name})
	}

	return out
}

// pageForTarget resolves the status page one target publishes to, or nil when
// policy says this incident must not reach it. Split out of eligiblePages purely
// to keep the two concerns apart: the loop dedups targets, this decides.
func (s *Service) pageForTarget(
	ctx context.Context, incident *models.Incident, target *db.StatusPageTarget,
) *models.StatusPage {
	// Resource override wins; nil means inherit the page.
	if target.ResourceAutoPublish != nil && !*target.ResourceAutoPublish {
		return nil
	}

	page, pageErr := s.db.GetStatusPage(ctx, incident.OrganizationUID, target.PageUID)
	if pageErr != nil || page == nil || !page.Enabled {
		return nil
	}

	if target.ResourceAutoPublish == nil && !page.AutoPublish {
		return nil
	}

	// A degraded incident (spec 2026-09-22-03) needs its own opt-in, which is
	// false on every page including new ones. "7 of the last 60 probes failed,
	// currently up" is an internal operations signal; a page that agreed to
	// announce outages has not agreed to announce intermittence. Checked AFTER
	// the auto-publish gate above, so turning auto-publish off still silences
	// everything.
	if incident.Kind == models.IncidentKindDegraded && !page.PublishDegraded {
		return nil
	}

	return page
}

// checkInMaintenance reports whether the check is inside an active maintenance
// window right now. It reads the window definitions directly rather than
// reusing the incidents service's cached copy — the auto-publish path is not
// the per-result hot path, and a stale cache here would publish a planned
// maintenance as an outage.
func (s *Service) checkInMaintenance(ctx context.Context, checkUID string) bool {
	windows, err := s.db.ListMaintenanceWindowsForCheck(ctx, checkUID)
	if err != nil {
		s.logger.WarnContext(ctx, "auto-publish: failed to load maintenance windows",
			"checkUid", checkUID, "error", err)

		return false
	}

	now := s.clock.Now()

	for _, window := range windows {
		if models.IsActiveAt(window, now) {
			return true
		}
	}

	return false
}

// AutoPublish creates (or reuses) the publication for one incident on one page.
// It is the body of the debounce job AND the delay-0 inline path, so every
// eligibility decision that must be re-evaluated at FIRE time lives here:
//
//   - the incident resolved during the debounce → publish nothing, ever. A
//     40-second blip is exactly what the delay exists to swallow;
//   - the incident became paging-suppressed, or the check entered a
//     maintenance window, in the meantime;
//   - a publication already exists (a concurrent job fire, or an operator who
//     published by hand while the timer ran) → reuse it, never mint a second.
//
// Idempotency is belt-and-braces: the read below catches the common case, and
// the partial unique index catches the racing writers the read cannot.
//
//nolint:cyclop // a flat list of fire-time guards; nesting them would hide them.
func (s *Service) AutoPublish(ctx context.Context, orgUID, incidentUID, statusPageUID string) error {
	incident, err := s.db.GetIncident(ctx, orgUID, incidentUID)
	if err != nil || incident == nil {
		return fmt.Errorf("auto-publish: incident %s not found: %w", incidentUID, err)
	}

	// The blip guard. Everything else in this function is bookkeeping; this is
	// the line that keeps a short outage off the public page.
	if incident.State == models.IncidentStateResolved {
		return nil
	}

	if incident.PagingSuppressed {
		return nil
	}

	if s.checkInMaintenance(ctx, incident.CheckUID) {
		return nil
	}

	// A page that vanished, or was disabled, during the debounce is not an
	// error worth retrying the job over — there is simply nowhere to publish.
	page, pageErr := s.db.GetStatusPage(ctx, orgUID, statusPageUID)
	if pageErr != nil || page == nil || !page.Enabled {
		return nil //nolint:nilerr // a missing/disabled page means "nothing to publish", not a failure.
	}

	// The page's own settings are re-read at fire time too: an operator who
	// turned auto-publish off during the debounce meant it.
	if !s.pageStillEligible(ctx, incident, statusPageUID) {
		return nil
	}

	existing, findErr := s.db.FindIncidentPublication(ctx, incidentUID, statusPageUID)

	switch {
	case findErr == nil && existing != nil:
		// Already published — a concurrent job fire, or an operator who
		// published by hand while the timer ran. Reuse, never duplicate.
		return nil
	case findErr != nil && !errors.Is(findErr, sql.ErrNoRows):
		return fmt.Errorf("auto-publish: look up existing publication: %w", findErr)
	}

	if s.joinSiblingEntry(ctx, orgUID, page, incident) {
		return nil
	}

	title := s.templatedTitle(ctx, orgUID, page, incident)
	now := s.clock.Now()

	pub := models.NewIncidentPublication(orgUID, page.UID, title.Value, now)
	pub.PublicTitleI18n = title.I18n
	pub.IncidentUID = &incident.UID
	pub.AutoCreated = true

	if err := s.createPublicationRow(ctx, pub); err != nil {
		if isUniqueViolation(err) {
			// Lost the race to a concurrent fire or a manual publish. The other
			// writer's row is the publication; ours never existed.
			return nil
		}

		return fmt.Errorf("auto-publish: create publication: %w", err)
	}

	tpl := templatesFor(page.Language)

	name := s.affectedName(ctx, orgUID, page, incident)

	_, changes := s.postUpdateWithImpacts(ctx, page, pub, models.StatusUpdateKindInvestigating,
		title, tpl.render(keyOpenedBody, name), nil, s.automaticWrite(ctx, pub, incident, true))

	s.emitWithChanges(ctx, orgUID, models.EventTypeStatusPageIncidentPublished, pub, "", changes)
	s.publishHint(ctx, orgUID)

	return nil
}

// joinSiblingEntry folds the incident into the public entry of a sibling on
// the page, and reports whether it did.
//
// One group, one public entry per page (spec 2026-08-24-14). Members each get
// their own incident: internally that is correct, publicly it would be six
// near-identical notices for one outage. The first member to publish owns the
// entry; this one appends an "also affecting X" note to it instead of minting
// a second.
//
// The same rule holds for the aggregates of this page that contain the check
// (spec 2026-12-06-03), with their siblings taken on this page only. An older
// member whose own job has not fired yet publishes first, so the entry is
// owned by the oldest incident whichever job fires first.
func (s *Service) joinSiblingEntry(
	ctx context.Context, orgUID string, page *models.StatusPage, incident *models.Incident,
) bool {
	if groupUID := s.incidentGroupUID(ctx, incident); groupUID != nil {
		if s.consolidateIntoSibling(ctx, page, incident, s.groupSiblingIncidents(ctx, incident, *groupUID, true)) {
			return true
		}
	}

	if len(s.coveringAggregates(ctx, page.UID, incident.CheckUID)) == 0 {
		return false
	}

	s.publishOlderAggregateSiblings(ctx, orgUID, page, incident)

	return s.consolidateIntoSibling(ctx, page, incident, s.aggregateSiblingIncidents(ctx, incident, page.UID, true))
}

// pageStillEligible re-runs the policy for one page at job fire time.
func (s *Service) pageStillEligible(ctx context.Context, incident *models.Incident, pageUID string) bool {
	for _, target := range s.eligiblePages(ctx, incident) {
		if target.page.UID == pageUID {
			return true
		}
	}

	return false
}

// OnIncidentResolved syncs every auto-created publication of an incident when
// the incident resolves. The page's auto_resolve policy crossed with
// human_touched_at decides what happens:
//
//   - never              → nothing at all;
//   - always             → resolve, whoever wrote it;
//   - if_untouched, clean → resolve with a templated `resolved` update;
//   - if_untouched, touched → post a templated `monitoring` note saying the
//     component recovered, and leave the final resolve to the human who took
//     the narrative over. Auto-resolving under them would overwrite a
//     deliberate editorial decision with a machine's opinion.
//
// Scope is "publications LINKED to this incident", not "publications a machine
// created". A publication an operator made with "Publish to status page" tracks
// the same incident an auto-published one does, and the page's autoResolve
// setting is the operator's own instruction about what should happen when it
// recovers — honoring it only for machine-minted rows made `if_untouched`
// behave exactly like `never` for every hand-published entry, which is how a
// publication came to outlive its incident by ten days (spec 2026-09-02-05).
//
// FREE-FORM publications — no incident_uid, the "we are migrating tonight"
// kind — are never touched by any policy. They track nothing, so there is no
// recovery that could close them; only their author can.
func (s *Service) OnIncidentResolved(ctx context.Context, incident *models.Incident) {
	if incident == nil {
		return
	}

	closable, covered := s.closablePublications(ctx, incident)

	// An entry that stays open (another member it covers is still down) still
	// hears that this member recovered: its levels drop accordingly.
	for _, pub := range covered {
		s.syncAutomaticImpacts(ctx, pub, incident, false)
	}

	for _, pub := range closable {
		page, pageErr := s.db.GetStatusPage(ctx, incident.OrganizationUID, pub.StatusPageUID)
		if pageErr != nil || page == nil {
			continue
		}

		s.applyResolvePolicy(ctx, page, pub, incident)
	}
}

// OnIncidentCheckDeleted closes the publications of an incident its check's
// deletion resolved. Unlike a recovery, a deletion is final: there is nothing
// left to watch and no recovery that could ever close the entry later, so the
// page's auto_resolve policy and human_touched_at are both ignored and the
// entry is resolved with a "the monitored resource was removed" update (spec
// 2026-11-05-05). A consolidated group entry still stays open while another
// member it covers is down, exactly as on a recovery.
func (s *Service) OnIncidentCheckDeleted(ctx context.Context, incident *models.Incident) {
	if incident == nil {
		return
	}

	closable, covered := s.closablePublications(ctx, incident)

	for _, pub := range covered {
		s.syncAutomaticImpacts(ctx, pub, incident, false)
	}

	for _, pub := range closable {
		page, pageErr := s.db.GetStatusPage(ctx, incident.OrganizationUID, pub.StatusPageUID)
		if pageErr != nil || page == nil {
			continue
		}

		s.resolveRemoved(ctx, page, pub, incident)
	}
}

// closablePublications lists the open publications a resolving incident may
// close: its own, plus the group and aggregate entries hanging off a
// sibling's incident,
// minus any consolidated entry that still covers a member that is down, which
// is returned apart (covered) so its impact levels can still follow the
// recovery.
func (s *Service) closablePublications(
	ctx context.Context, incident *models.Incident,
) ([]*models.IncidentPublication, []*models.IncidentPublication) {
	groupUID := s.incidentGroupUID(ctx, incident)

	pubs, err := s.db.ListIncidentPublications(ctx, &models.ListIncidentPublicationsFilter{
		OrganizationUID: incident.OrganizationUID,
		IncidentUID:     incident.UID,
		Limit:           100,
	})
	if err != nil {
		s.logger.WarnContext(ctx, "auto-resolve: failed to list publications",
			"incidentUid", incident.UID, "error", err)

		return nil, nil
	}

	candidates := make([]siblingScopedPublication, 0, len(pubs))
	for _, pub := range pubs {
		candidates = append(candidates, siblingScopedPublication{pub: pub, group: true, aggregate: true})
	}

	// The entry may hang off a SIBLING's incident: consolidation gave ownership
	// to whichever member published first, and that one may well have recovered
	// before this one. Without this the last member to recover would find no
	// publication of its own and the public entry would never close.
	var groupActive []*models.Incident

	if groupUID != nil {
		for _, pub := range s.groupSiblingPublications(ctx, incident, *groupUID) {
			candidates = append(candidates, siblingScopedPublication{pub: pub, group: true})
		}

		groupActive = s.groupSiblingIncidents(ctx, incident, *groupUID, true)
	}

	// Aggregate siblings are per page (spec 2026-12-06-03): on each page where
	// an aggregate contains the check, the entries hanging off its other
	// members, and the members still down there.
	aggregateActive := map[string][]*models.Incident{}

	for pageUID := range s.aggregatesByPage(ctx, incident.CheckUID) {
		for _, pub := range s.aggregateSiblingPublications(ctx, incident, pageUID) {
			candidates = append(candidates, siblingScopedPublication{pub: pub, aggregate: true})
		}

		aggregateActive[pageUID] = s.aggregateSiblingIncidents(ctx, incident, pageUID, true)
	}

	closable := make([]*models.IncidentPublication, 0, len(candidates))

	var covered []*models.IncidentPublication

	for _, candidate := range mergeSiblingScopes(candidates) {
		pub := candidate.pub

		// A consolidated public entry closes when the LAST member it covers
		// recovers. Closing it on the first recovery would announce "resolved"
		// while five sibling checks are still down (spec 2026-08-24-14). An
		// entry reached through a group waits for the group's members, one
		// reached through an aggregate for that page's aggregate members.
		var active []*models.Incident
		if candidate.group {
			active = groupActive
		}

		if candidate.aggregate {
			active = appendNewIncidents(active, aggregateActive[pub.StatusPageUID])
		}

		if s.publicationCoversActiveSibling(ctx, incident, pub, active) {
			s.logger.DebugContext(ctx, "auto-resolve: a covered member is still down, publication stays open",
				"incidentUid", incident.UID, "publicationUid", pub.UID)

			covered = append(covered, pub)

			continue
		}

		closable = append(closable, pub)
	}

	return closable, covered
}

// siblingScopedPublication is an open publication a resolving incident may
// close, with the sibling sets that may hold it open: its own entries answer
// to both, an entry reached through a group sibling to the group, one reached
// through an aggregate sibling to the aggregates of its page.
type siblingScopedPublication struct {
	pub       *models.IncidentPublication
	group     bool
	aggregate bool
}

// mergeSiblingScopes drops the resolved and free-form candidates and merges
// the scopes of an entry reached more than once (through its own incident, the
// group and an aggregate), keeping the first-seen order.
func mergeSiblingScopes(candidates []siblingScopedPublication) []siblingScopedPublication {
	index := make(map[string]int, len(candidates))
	out := make([]siblingScopedPublication, 0, len(candidates))

	for _, candidate := range candidates {
		if candidate.pub == nil || candidate.pub.IncidentUID == nil || candidate.pub.IsResolved() {
			continue
		}

		if at, dup := index[candidate.pub.UID]; dup {
			out[at].group = out[at].group || candidate.group
			out[at].aggregate = out[at].aggregate || candidate.aggregate

			continue
		}

		index[candidate.pub.UID] = len(out)
		out = append(out, candidate)
	}

	return out
}

// resolveRemoved resolves a publication whose check was deleted, whatever the
// page's auto_resolve policy says, and never posts a "monitoring" note: a
// deleted check will not recover. Same side effects as a policy resolve: the
// resolved update (which notifies subscribers), the
// status_page.incident.resolved event, the realtime hint and the page memo
// eviction. Reports whether the publication was resolved.
func (s *Service) resolveRemoved(
	ctx context.Context, page *models.StatusPage,
	pub *models.IncidentPublication, incident *models.Incident,
) bool {
	tpl := templatesFor(page.Language)

	title := tpl.render(keyRemovedGenericTitle, "")
	if name := s.affectedName(ctx, incident.OrganizationUID, page, incident); name != "" {
		title = tpl.render(keyRemovedTitle, name)
	}

	now := s.clock.Now()

	resolved := models.PublicationStateResolved
	if err := s.updatePublicationRow(ctx, pub, &models.IncidentPublicationUpdate{
		PublicState: &resolved,
		ResolvedAt:  &now,
	}); err != nil {
		s.logger.WarnContext(ctx, "check deleted: failed to resolve publication",
			"publicationUid", pub.UID, "error", err)

		return false
	}

	pub.PublicState = resolved
	pub.ResolvedAt = &now

	_, changes := s.postUpdateWithImpacts(ctx, page, pub, models.StatusUpdateKindResolved,
		title, tpl.render(keyRemovedBody, ""), nil, &impactWrite{closeAll: true})

	s.emitWithChanges(ctx, incident.OrganizationUID, models.EventTypeStatusPageIncidentResolved, pub, "", changes)
	s.publishHint(ctx, incident.OrganizationUID)

	return true
}

func (s *Service) applyResolvePolicy(
	ctx context.Context, page *models.StatusPage,
	pub *models.IncidentPublication, incident *models.Incident,
) {
	policy := models.AutoResolvePolicy(page.AutoResolve)
	if !policy.IsValid() {
		policy = models.AutoResolveIfUntouched
	}

	if policy == models.AutoResolveNever {
		// No narrative and no state change, but the component recovered: the
		// automation's level for it closes (a person's stays).
		s.syncAutomaticImpacts(ctx, pub, incident, false)

		return
	}

	touched := pub.HumanTouchedAt != nil
	tpl := templatesFor(page.Language)

	name := s.affectedName(ctx, incident.OrganizationUID, page, incident)

	now := s.clock.Now()

	if policy == models.AutoResolveIfUntouched && touched {
		_, changes := s.postUpdateWithImpacts(ctx, page, pub, models.StatusUpdateKindMonitoring,
			tpl.render(keyMonitoringTitle, name), tpl.render(keyMonitoringBody, name), nil,
			s.automaticWrite(ctx, pub, incident, false))

		s.emitWithChanges(ctx, incident.OrganizationUID, models.EventTypeStatusPageIncidentUpdated, pub, "", changes)
		s.publishHint(ctx, incident.OrganizationUID)

		return
	}

	resolved := models.PublicationStateResolved
	if err := s.updatePublicationRow(ctx, pub, &models.IncidentPublicationUpdate{
		PublicState: &resolved,
		ResolvedAt:  &now,
	}); err != nil {
		s.logger.WarnContext(ctx, "auto-resolve: failed to resolve publication",
			"publicationUid", pub.UID, "error", err)

		return
	}

	pub.PublicState = resolved
	pub.ResolvedAt = &now

	_, changes := s.postUpdateWithImpacts(ctx, page, pub, models.StatusUpdateKindResolved,
		tpl.render(keyResolvedTitle, name), tpl.render(keyResolvedBody, name), nil, &impactWrite{closeAll: true})

	s.emitWithChanges(ctx, incident.OrganizationUID, models.EventTypeStatusPageIncidentResolved, pub, "", changes)
	s.publishHint(ctx, incident.OrganizationUID)
}

// OnIncidentReopened handles a relapse: the SAME publication is reopened
// (resolved_at cleared, state back to investigating, a templated update posted)
// rather than a second public entry being minted. A customer watching a flappy
// service should see one incident with a history, not five.
//
// A publication that was never resolved is left alone — the incident relapsed
// while the page still showed it as ongoing, which is already correct.
//
// Scope MUST mirror OnIncidentResolved: "linked to this incident", not
// "created by a machine". The two are one loop with two directions, and gating
// them differently is a trapdoor — once auto-resolve could close a
// hand-published entry, a reopen guard that still asked `auto_created` would
// leave that entry sitting at `resolved` through the relapse. The public page
// would then read GREEN during a live outage, which is strictly worse than the
// amber-while-healthy state this spec set out to fix (spec 2026-09-02-05).
func (s *Service) OnIncidentReopened(ctx context.Context, incident *models.Incident) {
	if incident == nil {
		return
	}

	pubs, err := s.db.ListIncidentPublications(ctx, &models.ListIncidentPublicationsFilter{
		OrganizationUID: incident.OrganizationUID,
		IncidentUID:     incident.UID,
		Limit:           100,
	})
	if err != nil {
		s.logger.WarnContext(ctx, "relapse: failed to list publications",
			"incidentUid", incident.UID, "error", err)

		return
	}

	if len(pubs) == 0 {
		// Nothing published yet — a relapse inside the reopen cooldown of an
		// incident that never made it to a page goes through the normal open
		// path (debounce included).
		s.OnIncidentOpened(ctx, incident)

		return
	}

	for _, pub := range pubs {
		if pub.IncidentUID == nil {
			continue
		}

		// Still open (auto_resolve never, or touched): only its levels follow
		// the relapse.
		if !pub.IsResolved() {
			s.syncAutomaticImpacts(ctx, pub, incident, true)

			continue
		}

		page, pageErr := s.db.GetStatusPage(ctx, incident.OrganizationUID, pub.StatusPageUID)
		if pageErr != nil || page == nil {
			continue
		}

		investigating := models.PublicationStateInvestigating
		if err := s.updatePublicationRow(ctx, pub, &models.IncidentPublicationUpdate{
			PublicState:     &investigating,
			ClearResolvedAt: true,
		}); err != nil {
			s.logger.WarnContext(ctx, "relapse: failed to reopen publication",
				"publicationUid", pub.UID, "error", err)

			continue
		}

		pub.PublicState = investigating
		pub.ResolvedAt = nil

		tpl := templatesFor(page.Language)

		name := s.affectedName(ctx, incident.OrganizationUID, page, incident)

		_, changes := s.postUpdateWithImpacts(ctx, page, pub, models.StatusUpdateKindInvestigating,
			tpl.render(keyRelapseTitle, name), tpl.render(keyRelapseBody, name), nil,
			s.automaticWrite(ctx, pub, incident, true))

		s.emitWithChanges(ctx, incident.OrganizationUID, models.EventTypeStatusPageIncidentUpdated, pub, "", changes)
		s.publishHint(ctx, incident.OrganizationUID)
	}
}
