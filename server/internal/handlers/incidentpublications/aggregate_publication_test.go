package incidentpublications_test

// Auto-publishing incidents of an aggregate component's checks (spec
// 2026-12-06-03): an aggregate follows every publication rule a group
// component does, with a sibling set taken per page.

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
)

// addMember creates a check (optionally shown on the page as its own
// component under ownName) and returns it.
func (s *pubSetup) addMember(slug, ownName string) *models.Check {
	s.t.Helper()

	ctx := s.t.Context()
	check := models.NewCheck(s.org.UID, slug, "http")
	require.NoError(s.t, s.dbSvc.CreateCheck(ctx, check))

	if ownName != "" {
		s.addCheckResource(check, ownName)
	}

	return check
}

// addCheckResource shows a check on the page as its own component.
func (s *pubSetup) addCheckResource(check *models.Check, name string) *models.StatusPageResource {
	s.t.Helper()

	resource := models.NewStatusPageResource(s.section.UID, check.UID, 50)
	resource.PublicName = &name
	require.NoError(s.t, s.dbSvc.CreateStatusPageResource(s.t.Context(), resource))

	return resource
}

// addAggregate creates an aggregate component of the given checks, picked by
// hand, with its members materialized as the reconciler would.
func (s *pubSetup) addAggregate(name string, members ...*models.Check) *models.StatusPageResource {
	s.t.Helper()

	ctx := s.t.Context()
	uids := make([]string, 0, len(members))

	for _, member := range members {
		uids = append(uids, member.UID)
	}

	resource := models.NewStatusPageAggregateResource(s.section.UID, &models.ResourceSelector{CheckUIDs: uids}, 10)
	resource.PublicName = &name
	require.NoError(s.t, s.dbSvc.CreateStatusPageResource(ctx, resource))
	require.NoError(s.t, s.dbSvc.UpdateStatusPageResourceMembers(ctx, resource.UID, uids, nil))

	return resource
}

// openImpacts returns the page's current levels by resource UID; a component
// back to operational has no open row.
func (s *pubSetup) openImpacts() map[string]models.ComponentImpact {
	s.t.Helper()

	rows, err := s.dbSvc.ListOpenImpactsForPage(s.t.Context(), s.org.UID, s.page.UID)
	require.NoError(s.t, err)

	out := map[string]models.ComponentImpact{}
	for _, row := range rows {
		out[row.StatusPageResourceUID] = row.Impact
	}

	return out
}

// aggregateProbe builds a page that shows nothing but one aggregate, "Core
// platform", of the setup's check and len(ownNames) other members. A non-empty
// own name also shows that member as its own component.
func aggregateProbe(t *testing.T, ownNames ...string) (*pubSetup, *models.StatusPageResource, []*models.Check) {
	t.Helper()

	probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0, noResource: true})

	members := make([]*models.Check, 0, 1+len(ownNames))
	members = append(members, probe.check)

	for idx, name := range ownNames {
		members = append(members, probe.addMember("core-member-"+string(rune('a'+idx)), name))
	}

	return probe, probe.addAggregate("Core platform", members...), members
}

func TestAggregateMemberPublishesThroughItsAggregate(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	probe, aggregate, members := aggregateProbe(t, "")

	openIncident(t, probe, probe.check, "payments-api is down")

	pubs := probe.publications()
	r.Len(pubs, 1, "a check shown only through an aggregate must still publish")
	r.Contains(pubs[0].PublicTitle, "Core platform", "the entry names the component")
	r.Equal(map[string]models.ComponentImpact{aggregate.UID: models.ComponentImpactPartial},
		probe.openImpacts(), "one member of two down")

	public := probe.publicJSON()
	r.Contains(public, "Core platform")
	r.NotContains(public, *members[1].Slug, "an aggregate never names its members")
}

func TestAggregateMembersConsolidateIntoOneEntry(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// The second member is also its own component, so its joining is news.
	probe, aggregate, members := aggregateProbe(t, "Core worker")

	first := openIncident(t, probe, probe.check, "payments-api is down")

	pubs := probe.publications()
	r.Len(pubs, 1)
	r.Equal(models.ComponentImpactPartial, probe.openImpacts()[aggregate.UID])

	baseline := len(probe.updateKinds(pubs[0]))

	probe.clk.Advance(20 * time.Second)
	openIncident(t, probe, members[1], "core-member-a is down")

	pubs = probe.publications()
	r.Len(pubs, 1, "a second member must not mint a second public entry")
	r.Equal(first.UID, *pubs[0].IncidentUID)

	kinds := probe.updateKinds(pubs[0])
	r.Len(kinds, baseline+1, "the joining member appends an 'also affecting' note")
	r.Contains(kinds, models.StatusUpdateKindInfo)
	r.Contains(probe.publicJSON(), "Core worker")

	r.Equal(models.ComponentImpactMajor, probe.openImpacts()[aggregate.UID], "all enabled members down")
}

func TestAggregateMemberWithNoComponentOfItsOwnIsNeverNamed(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	probe, aggregate, members := aggregateProbe(t, "")

	openIncident(t, probe, probe.check, "payments-api is down")

	pubs := probe.publications()
	r.Len(pubs, 1)

	baseline := len(probe.updateKinds(pubs[0]))

	probe.clk.Advance(20 * time.Second)
	openIncident(t, probe, members[1], "core-member-a is down")

	r.Len(probe.publications(), 1, "the member still consolidates")
	r.Len(probe.updateKinds(pubs[0]), baseline,
		"a member only visible through the aggregate adds no note naming the aggregate again")
	r.Equal(models.ComponentImpactMajor, probe.openImpacts()[aggregate.UID],
		"but the level still moves to major_outage")
}

func TestAggregateEntryClosesOnlyWithTheLastMember(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	probe, aggregate, members := aggregateProbe(t, "", "")

	first := openIncident(t, probe, probe.check, "payments-api is down")

	probe.clk.Advance(time.Minute)

	second := openIncident(t, probe, members[1], "core-member-a is down")

	probe.clk.Advance(time.Minute)
	resolveIncident(t, probe, first)

	pubs := probe.publications()
	r.Len(pubs, 1)
	r.False(pubs[0].IsResolved(), "the entry stays open while a covered member is down")
	r.Equal(models.ComponentImpactPartial, probe.openImpacts()[aggregate.UID], "one member of three down")

	probe.clk.Advance(time.Minute)
	resolveIncident(t, probe, second)

	pubs = probe.publications()
	r.Len(pubs, 1)
	r.True(pubs[0].IsResolved(), "the entry closes with the last member, whoever owns it")
	r.Empty(probe.openImpacts())
}

// TestSharedCheckAcrossTwoAggregates: a check in aggregates A and B of one page.
func TestSharedCheckAcrossTwoAggregates(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0, noResource: true})
	shared := probe.check
	onlyA := probe.addMember("only-a", "")
	onlyB := probe.addMember("only-b", "")

	aggA := probe.addAggregate("Component A", shared, onlyA)
	aggB := probe.addAggregate("Component B", shared, onlyB)

	sharedIncident := openIncident(t, probe, shared, "shared is down")

	pubs := probe.publications()
	r.Len(pubs, 1, "one entry for the page")
	r.Equal(map[string]models.ComponentImpact{
		aggA.UID: models.ComponentImpactPartial,
		aggB.UID: models.ComponentImpactPartial,
	}, probe.openImpacts(), "an impact on each covering aggregate")

	probe.clk.Advance(time.Minute)

	memberB := openIncident(t, probe, onlyB, "only-b is down")
	r.Len(probe.publications(), 1, "a member of B joins the shared entry")
	r.Equal(models.ComponentImpactMajor, probe.openImpacts()[aggB.UID])

	probe.clk.Advance(time.Minute)
	resolveIncident(t, probe, sharedIncident)

	pubs = probe.publications()
	r.Len(pubs, 1)
	r.False(pubs[0].IsResolved(), "B's member is still down")
	r.Equal(map[string]models.ComponentImpact{aggB.UID: models.ComponentImpactPartial}, probe.openImpacts(),
		"A is back to operational, B still has one member down")

	probe.clk.Advance(time.Minute)
	resolveIncident(t, probe, memberB)

	r.True(probe.publications()[0].IsResolved())
	r.Empty(probe.openImpacts())
}

func TestCheckShownAloneAndThroughAnAggregate(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	// The default setup shows the check as its own component.
	probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0})
	other := probe.addMember("other", "")
	aggregate := probe.addAggregate("Core platform", probe.check, other)

	openIncident(t, probe, probe.check, "payments-api is down")

	r.Len(probe.publications(), 1, "one entry per page")
	r.Equal(map[string]models.ComponentImpact{
		probe.resource.UID: models.ComponentImpactMajor,
		aggregate.UID:      models.ComponentImpactPartial,
	}, probe.openImpacts(), "an impact on each component")
}

// TestMemberRemovedWhileEntryOpen: leaving an aggregate neither closes nor
// edits the entry; it then follows the incidents it hangs off.
func TestMemberRemovedWhileEntryOpen(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	probe, aggregate, members := aggregateProbe(t, "")

	first := openIncident(t, probe, probe.check, "payments-api is down")

	probe.clk.Advance(time.Minute)
	openIncident(t, probe, members[1], "core-member-a is down")

	pubs := probe.publications()
	r.Len(pubs, 1)

	updates := len(probe.updateKinds(pubs[0]))

	r.NoError(probe.dbSvc.UpdateStatusPageResourceMembers(t.Context(), aggregate.UID, nil, []string{members[1].UID}))

	pubs = probe.publications()
	r.False(pubs[0].IsResolved(), "removing a member does not close the entry")
	r.Len(probe.updateKinds(pubs[0]), updates, "nor post anything on it")

	probe.clk.Advance(time.Minute)
	resolveIncident(t, probe, first)

	r.True(probe.publications()[0].IsResolved(),
		"the entry follows the incident it hangs off: a former member no longer holds it open")
}

// TestAggregateDebounceRace: two members' publish jobs firing in either order
// give one entry owned by the oldest incident.
func TestAggregateDebounceRace(t *testing.T) {
	t.Parallel()

	for _, newerFirst := range []bool{true, false} {
		name := "older job first"
		if newerFirst {
			name = "newer job first"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx := t.Context()

			probe := newPubSetup(t, setupOptions{
				autoPublish: true, delaySeconds: 60, withScheduler: true, noResource: true,
			})
			other := probe.addMember("other", "Core worker")
			probe.addAggregate("Core platform", probe.check, other)

			older := openIncident(t, probe, probe.check, "payments-api is down")

			probe.clk.Advance(10 * time.Second)

			newer := openIncident(t, probe, other, "other is down")

			r.Len(probe.scheduler.calls, 2, "each member schedules its own job")
			r.Empty(probe.publications())

			probe.clk.Advance(2 * time.Minute)

			order := []*models.Incident{older, newer}
			if newerFirst {
				order = []*models.Incident{newer, older}
			}

			for _, incident := range order {
				r.NoError(probe.pubs.AutoPublish(ctx, probe.org.UID, incident.UID, probe.page.UID))
			}

			pubs := probe.publications()
			r.Len(pubs, 1, "one entry whichever job fires first")
			r.Equal(older.UID, *pubs[0].IncidentUID, "owned by the oldest incident")
		})
	}
}

// TestAggregateOldSiblingIsNotRevived: a member down long before, with no
// entry on the page, is not published by a newer member's job.
func TestAggregateOldSiblingIsNotRevived(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	probe, _, members := aggregateProbe(t, "")

	longDown := models.NewIncident(probe.org.UID, members[1].UID, probe.clk.Now(), "core-member-a is down")
	r.NoError(probe.dbSvc.CreateIncident(t.Context(), longDown))

	probe.clk.Advance(time.Hour)

	incident := openIncident(t, probe, probe.check, "payments-api is down")

	pubs := probe.publications()
	r.Len(pubs, 1)
	r.Equal(incident.UID, *pubs[0].IncidentUID)

	probe.clk.Advance(time.Minute)
	resolveIncident(t, probe, incident)

	r.True(probe.publications()[0].IsResolved(),
		"a member down before the entry started does not hold it open")
}

// aggFaultyDB fails the aggregate reads of the publication policy.
type aggFaultyDB struct {
	db.Service

	// targetsErrWithoutGroup fails the target lookups made without a group:
	// the aggregate lookups, while eligibility (which passes the group) works.
	targetsErrWithoutGroup bool
	membersErr             bool
	countsErr              bool
	// incidentErrFor fails GetIncident for this incident UID.
	incidentErrFor string
	// listIncidentsErr fails the sibling incident listings.
	listIncidentsErr bool
}

func (f *aggFaultyDB) ListIncidents(
	ctx context.Context, filter *models.ListIncidentsFilter,
) ([]*models.Incident, int64, error) {
	if f.listIncidentsErr {
		return nil, 0, errInjected
	}

	return f.Service.ListIncidents(ctx, filter)
}

func (f *aggFaultyDB) ListStatusPageTargetsForCheck(
	ctx context.Context, checkUID string, checkGroupUID *string,
) ([]*db.StatusPageTarget, error) {
	if f.targetsErrWithoutGroup && checkGroupUID == nil {
		return nil, errInjected
	}

	return f.Service.ListStatusPageTargetsForCheck(ctx, checkUID, checkGroupUID)
}

func (f *aggFaultyDB) ListStatusPageResourceMembers(
	ctx context.Context, resourceUIDs []string, enabledOnly bool,
) (map[string][]string, error) {
	if f.membersErr {
		return nil, errInjected
	}

	return f.Service.ListStatusPageResourceMembers(ctx, resourceUIDs, enabledOnly)
}

func (f *aggFaultyDB) GetStatusPageResourceMemberStatusCounts(
	ctx context.Context, orgUID string, resourceUIDs []string,
) (map[string]map[models.CheckStatus]int, error) {
	if f.countsErr {
		return nil, errInjected
	}

	return f.Service.GetStatusPageResourceMemberStatusCounts(ctx, orgUID, resourceUIDs)
}

func (f *aggFaultyDB) GetIncident(ctx context.Context, orgUID, uid string) (*models.Incident, error) {
	if uid == f.incidentErrFor {
		return nil, errInjected
	}

	return f.Service.GetIncident(ctx, orgUID, uid)
}

// faultyPubs returns a publication service over the probe's database, read
// through the fault wrapper.
func faultyPubs(probe *pubSetup, fault *aggFaultyDB) *incidentpublications.Service {
	fault.Service = probe.dbSvc

	return incidentpublications.NewService(fault, probe.clk, nil)
}

func TestAggregatePublicationFaults(t *testing.T) {
	t.Parallel()

	t.Run("a failed aggregate lookup still publishes through the group", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		ctx := t.Context()

		probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0, noResource: true})

		group := models.NewCheckGroup(probe.org.UID, "Payments", "payments")
		r.NoError(probe.dbSvc.CreateCheckGroup(ctx, group))
		r.NoError(probe.dbSvc.UpdateCheck(ctx, probe.check.UID, &models.CheckUpdate{CheckGroupUID: &group.UID}))

		groupName := "Payments"
		groupRes := models.NewStatusPageGroupResource(probe.section.UID, group.UID, 1)
		groupRes.PublicName = &groupName
		r.NoError(probe.dbSvc.CreateStatusPageResource(ctx, groupRes))
		probe.addAggregate("Core platform", probe.check)

		svc := faultyPubs(probe, &aggFaultyDB{targetsErrWithoutGroup: true})

		incident := models.NewIncident(probe.org.UID, probe.check.UID, probe.clk.Now(), "payments-api is down")
		r.NoError(probe.dbSvc.CreateIncident(ctx, incident))
		svc.OnIncidentOpened(ctx, incident)

		r.Len(probe.publications(), 1)
	})

	t.Run("failed member and count reads still publish on the aggregate", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		ctx := t.Context()

		probe, aggregate, _ := aggregateProbe(t, "")
		svc := faultyPubs(probe, &aggFaultyDB{membersErr: true, countsErr: true})

		incident := models.NewIncident(probe.org.UID, probe.check.UID, probe.clk.Now(), "payments-api is down")
		r.NoError(probe.dbSvc.CreateIncident(ctx, incident))
		svc.OnIncidentOpened(ctx, incident)

		r.Len(probe.publications(), 1)
		r.Contains(probe.openImpacts(), aggregate.UID, "the level falls back to what is known")
	})

	t.Run("a failed sibling listing publishes the member on its own", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		ctx := t.Context()

		probe, _, members := aggregateProbe(t, "")
		svc := faultyPubs(probe, &aggFaultyDB{listIncidentsErr: true})

		for _, check := range []*models.Check{probe.check, members[1]} {
			incident := models.NewIncident(probe.org.UID, check.UID, probe.clk.Now(), "member is down")
			r.NoError(probe.dbSvc.CreateIncident(ctx, incident))
			svc.OnIncidentOpened(ctx, incident)
			probe.clk.Advance(time.Second)
		}

		r.Len(probe.publications(), 2, "without siblings nothing consolidates, but nothing is lost")
	})

	t.Run("an older sibling that cannot be published first leaves the newer one to publish", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		ctx := t.Context()

		probe, _, members := aggregateProbe(t, "")

		older := models.NewIncident(probe.org.UID, probe.check.UID, probe.clk.Now(), "payments-api is down")
		r.NoError(probe.dbSvc.CreateIncident(ctx, older))

		probe.clk.Advance(10 * time.Second)

		newer := models.NewIncident(probe.org.UID, members[1].UID, probe.clk.Now(), "core-member-a is down")
		r.NoError(probe.dbSvc.CreateIncident(ctx, newer))

		svc := faultyPubs(probe, &aggFaultyDB{incidentErrFor: older.UID})
		r.NoError(svc.AutoPublish(ctx, probe.org.UID, newer.UID, probe.page.UID))

		pubs := probe.publications()
		r.Len(pubs, 1)
		r.Equal(newer.UID, *pubs[0].IncidentUID)
	})
}

// TestCheckInGroupAndAggregate: two checks in one group AND one aggregate of
// the same page, failing at the same instant. One entry, reached through both
// sibling sets, closing with the last member; a member's earlier outage that
// ended before the entry is never listed on it.
func TestCheckInGroupAndAggregate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0, noResource: true})

	group := models.NewCheckGroup(probe.org.UID, "Payments", "payments")
	r.NoError(probe.dbSvc.CreateCheckGroup(ctx, group))
	r.NoError(probe.dbSvc.UpdateCheck(ctx, probe.check.UID, &models.CheckUpdate{CheckGroupUID: &group.UID}))

	other := models.NewCheck(probe.org.UID, "payments-ledger", "http")
	other.CheckGroupUID = &group.UID
	r.NoError(probe.dbSvc.CreateCheck(ctx, other))

	groupName := "Payments"
	groupRes := models.NewStatusPageGroupResource(probe.section.UID, group.UID, 1)
	groupRes.PublicName = &groupName
	r.NoError(probe.dbSvc.CreateStatusPageResource(ctx, groupRes))

	aggregate := probe.addAggregate("Core platform", probe.check, other)

	// An earlier outage of the second member, over before anything published.
	past := models.NewIncident(probe.org.UID, other.UID, probe.clk.Now().Add(-time.Hour), "payments-ledger was down")
	r.NoError(probe.dbSvc.CreateIncident(ctx, past))
	resolveIncident(t, probe, past)

	first := openIncident(t, probe, probe.check, "payments-api is down")
	second := openIncident(t, probe, other, "payments-ledger is down")

	pubs := probe.publications()
	r.Len(pubs, 1)
	r.Equal(map[string]models.ComponentImpact{
		groupRes.UID:  models.ComponentImpactMajor,
		aggregate.UID: models.ComponentImpactMajor,
	}, probe.openImpacts())
	r.Contains(probe.publicJSON(), "Core platform")

	owner, last := first, second
	if *pubs[0].IncidentUID == second.UID {
		owner, last = second, first
	}

	probe.clk.Advance(time.Minute)
	resolveIncident(t, probe, owner)
	r.False(probe.publications()[0].IsResolved())

	probe.clk.Advance(time.Minute)
	resolveIncident(t, probe, last)
	r.True(probe.publications()[0].IsResolved())
	r.Empty(probe.openImpacts())
}

// TestUnnamedAggregateNeverNamesItsMember: an aggregate always has a public
// name through the API; a row without one must still not fall back to the
// member check's name.
func TestUnnamedAggregateNeverNamesItsMember(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0, noResource: true})

	secret := "Internal payments shard"
	r.NoError(probe.dbSvc.UpdateCheck(ctx, probe.check.UID, &models.CheckUpdate{Name: &secret}))

	aggregate := models.NewStatusPageAggregateResource(probe.section.UID,
		&models.ResourceSelector{CheckUIDs: []string{probe.check.UID}}, 1)
	r.NoError(probe.dbSvc.CreateStatusPageResource(ctx, aggregate))
	r.NoError(probe.dbSvc.UpdateStatusPageResourceMembers(ctx, aggregate.UID, []string{probe.check.UID}, nil))

	openIncident(t, probe, probe.check, "payments-api is down")

	pubs := probe.publications()
	r.Len(pubs, 1)
	r.NotContains(pubs[0].PublicTitle, secret)
	r.NotContains(probe.publicJSON(), secret)
}

// TestResolvingAnIncidentWithoutCheckSkipsAggregates: an incident with no
// check (an SLO burn) has no aggregate to look up.
func TestResolvingAnIncidentWithoutCheckSkipsAggregates(t *testing.T) {
	t.Parallel()

	probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0})

	probe.pubs.OnIncidentResolved(t.Context(), &models.Incident{
		UID: "no-check", OrganizationUID: probe.org.UID, State: models.IncidentStateResolved,
	})

	require.Empty(t, probe.publications())
}

// TestAggregateMembersFailingAtTheSameInstant: the UID breaks the tie, and
// the two members still share one entry.
func TestAggregateMembersFailingAtTheSameInstant(t *testing.T) {
	t.Parallel()

	probe, _, members := aggregateProbe(t, "")

	openIncident(t, probe, probe.check, "payments-api is down")
	openIncident(t, probe, members[1], "core-member-a is down")

	require.Len(t, probe.publications(), 1)
}

// TestUnnamedComponentsFallBackToGroupAndCheckNames: a group or check
// component without a public name is named after the group or the check, the
// fallback an aggregate never gets.
func TestUnnamedComponentsFallBackToGroupAndCheckNames(t *testing.T) {
	t.Parallel()

	t.Run("group", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		ctx := t.Context()

		probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0, noResource: true})

		group := models.NewCheckGroup(probe.org.UID, "Billing platform", "billing-platform")
		r.NoError(probe.dbSvc.CreateCheckGroup(ctx, group))
		r.NoError(probe.dbSvc.UpdateCheck(ctx, probe.check.UID, &models.CheckUpdate{CheckGroupUID: &group.UID}))
		r.NoError(probe.dbSvc.CreateStatusPageResource(ctx,
			models.NewStatusPageGroupResource(probe.section.UID, group.UID, 1)))

		openIncident(t, probe, probe.check, "payments-api is down")

		pubs := probe.publications()
		r.Len(pubs, 1)
		r.Contains(pubs[0].PublicTitle, "Billing platform")
	})

	t.Run("check", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		ctx := t.Context()

		probe := newPubSetup(t, setupOptions{autoPublish: true, delaySeconds: 0, noResource: true})

		name := "Checkout API"
		r.NoError(probe.dbSvc.UpdateCheck(ctx, probe.check.UID, &models.CheckUpdate{Name: &name}))
		r.NoError(probe.dbSvc.CreateStatusPageResource(ctx,
			models.NewStatusPageResource(probe.section.UID, probe.check.UID, 1)))

		openIncident(t, probe, probe.check, "payments-api is down")

		pubs := probe.publications()
		r.Len(pubs, 1)
		r.Contains(pubs[0].PublicTitle, name)
	})
}
