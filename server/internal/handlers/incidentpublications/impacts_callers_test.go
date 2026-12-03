package incidentpublications_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
)

// lastUpdate returns the newest timeline update of a publication.
func (s *delSetup) lastUpdate(pubUID string) incidentpublications.PublicationUpdateResponse {
	s.t.Helper()

	pub, err := s.pubs.GetPublication(s.t.Context(), s.org.Slug, s.page.UID, pubUID)
	require.NoError(s.t, err)
	require.NotEmpty(s.t, pub.Updates)

	return pub.Updates[len(pub.Updates)-1]
}

// updateCount returns how many timeline updates a publication has.
func (s *delSetup) updateCount(pubUID string) int {
	s.t.Helper()

	pub, err := s.pubs.GetPublication(s.t.Context(), s.org.Slug, s.page.UID, pubUID)
	require.NoError(s.t, err)

	return len(pub.Updates)
}

// runImpactCallerScenarios covers resolving through PATCH, callers without a
// user and the group member count (spec 2026-12-03-03, audit punch list).
func runImpactCallerScenarios(t *testing.T, newDB func(t *testing.T) db.Service) {
	t.Helper()

	t.Run("resolving_through_patch_threads_the_changes_on_an_update", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)
		ctx := t.Context()

		_, api := s.addResource("api", "API")
		_, web := s.addResource("web", "Website")

		created, err := s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title: "Trouble",
				Components: components(
					set(api, models.ComponentImpactMajor), set(web, models.ComponentImpactDegraded),
				),
			})
		r.NoError(err)
		r.Equal(0, s.updateCount(created.UID), "no body, no update")

		s.clk.Advance(time.Minute)

		state := string(models.PublicationStateResolved)
		patched, err := s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{State: &state})
		r.NoError(err)
		r.Equal(state, patched.State)
		r.NotNil(patched.ResolvedAt)
		r.Empty(patched.Components)
		r.Empty(s.openImpacts())

		update := s.lastUpdate(created.UID)
		r.Equal(string(models.StatusUpdateKindResolved), update.Kind)
		r.Equal("Trouble", update.Title)
		r.Len(update.ComponentChanges, 2, "the timeline shows both components back to operational")

		for _, change := range update.ComponentChanges {
			r.Equal(models.ComponentImpactOperational, change.To)
		}

		// Resolving again closes nothing: no second update.
		_, err = s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{State: &state})
		r.NoError(err)
		r.Equal(1, s.updateCount(created.UID))

		// Resolving an entry without levels posts nothing either.
		plain, err := s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{Title: "Quiet"})
		r.NoError(err)

		_, err = s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, plain.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{State: &state})
		r.NoError(err)
		r.Equal(0, s.updateCount(plain.UID))
	})

	t.Run("a_token_callers_impact_survives_the_automation", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)
		ctx := t.Context()

		check, api := s.addResource("api", "API")
		incident := s.open(check)
		pub := s.onlyPublication()
		r.Equal(models.ComponentImpactMajor, s.openImpacts()[api.UID])

		// A caller without a user (MCP's API token) lowers the level.
		patched, err := s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, pub.UID, "",
			&incidentpublications.UpdatePublicationRequest{
				Components: components(set(api, models.ComponentImpactDegraded)),
			})
		r.NoError(err)
		r.Len(patched.Components, 1)
		r.Nil(patched.Components[0].SetBy, "no user to name")
		r.Nil(patched.Components[0].SetByUID)
		r.NotNil(patched.Components[0].SetByKind)
		r.Equal(models.ImpactSetByAPIToken, *patched.Components[0].SetByKind)

		// Recovery: the automation would close it, but the token's level stays.
		s.recover(incident)
		r.Equal(models.ComponentImpactDegraded, s.openImpacts()[api.UID])

		// A user's level is reported as such.
		patched, err = s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, pub.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{
				Components: components(set(api, models.ComponentImpactPartial)),
			})
		r.NoError(err)
		r.Len(patched.Components, 1)
		r.NotNil(patched.Components[0].SetByKind)
		r.Equal(models.ImpactSetByUser, *patched.Components[0].SetByKind)
		r.NotNil(patched.Components[0].SetByUID)
	})

	t.Run("a_group_level_counts_the_members_the_page_counts", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)
		ctx := t.Context()

		members, core := s.addGroup("Edge", 3)

		// A disabled member is out of the page's group roll-up: the two
		// enabled members are the whole group.
		disabled := false
		r.NoError(s.db.UpdateCheck(ctx, members[2].UID, &models.CheckUpdate{Enabled: &disabled}))

		s.open(members[0])
		r.Equal(models.ComponentImpactPartial, s.openImpacts()[core.UID], "one of two enabled members down")

		s.open(members[1])
		r.Equal(models.ComponentImpactMajor, s.openImpacts()[core.UID], "every enabled member down")
	})

	t.Run("a_group_with_only_degraded_members_is_degraded", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)
		ctx := t.Context()

		optIn := true
		r.NoError(s.db.UpdateStatusPage(ctx, s.page.UID, &models.StatusPageUpdate{PublishDegraded: &optIn}))

		members, core := s.addGroup("Core", 2)

		incident := models.NewIncident(s.org.UID, members[0].UID, s.clk.Now(), "Core is slow")
		incident.Kind = models.IncidentKindDegraded
		r.NoError(s.db.CreateIncident(ctx, incident))
		s.pubs.OnIncidentOpened(ctx, incident)

		r.Equal(models.ComponentImpactDegraded, s.openImpacts()[core.UID])
	})
}

//nolint:tparallel // the scenarios are shared with the Postgres variant, whose subtests share one database.
func TestPublicationImpactCallers(t *testing.T) {
	t.Parallel()

	runImpactCallerScenarios(t, func(t *testing.T) db.Service {
		t.Helper()

		dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
		require.NoError(t, err)
		require.NoError(t, dbSvc.Initialize(t.Context()))
		t.Cleanup(func() { _ = dbSvc.Close() })

		return dbSvc
	})
}

// impactFaultDB fails the impact write and, optionally, the group counts.
type impactFaultDB struct {
	db.Service

	impactErr error
	countErr  error
}

func (f *impactFaultDB) SetPublicationImpacts(
	ctx context.Context, orgUID, pubUID string, changes []models.ImpactChange, opts models.ImpactWriteOptions,
) ([]models.ImpactTransition, error) {
	if f.impactErr != nil {
		return nil, f.impactErr
	}

	return f.Service.SetPublicationImpacts(ctx, orgUID, pubUID, changes, opts)
}

func (f *impactFaultDB) GetCheckGroupStatusCounts(
	ctx context.Context, orgUID string,
) (map[string]map[models.CheckStatus]int, error) {
	if f.countErr != nil {
		return nil, f.countErr
	}

	return f.Service.GetCheckGroupStatusCounts(ctx, orgUID)
}

// faultSetup is a page with one component, served by a service reading
// through fault.
func faultSetup(t *testing.T, fault *impactFaultDB) (*delSetup, *models.StatusPageResource) {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	s := newDelSetup(t, dbSvc, models.AutoResolveIfUntouched)
	_, api := s.addResource("api", "API")

	fault.Service = dbSvc
	s.pubs = incidentpublications.NewService(fault, s.clk, nil)

	return s, api
}

func TestPublicationImpactWriteFailures(t *testing.T) {
	t.Parallel()

	t.Run("create_without_body_fails_when_the_levels_fail", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		s, api := faultSetup(t, &impactFaultDB{impactErr: errInjected})

		_, err := s.pubs.CreatePublication(t.Context(), s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title: "Trouble", Components: components(set(api, models.ComponentImpactMajor)),
			})
		r.ErrorIs(err, errInjected)
	})

	t.Run("create_with_body_fails_when_the_levels_fail", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		s, api := faultSetup(t, &impactFaultDB{impactErr: errInjected})

		body := "On it."
		_, err := s.pubs.CreatePublication(t.Context(), s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title: "Trouble", BodyMarkdown: &body,
				Components: components(set(api, models.ComponentImpactMajor)),
			})
		r.ErrorIs(err, incidentpublications.ErrUpdateWriteFailed)
	})

	t.Run("patch_fails_when_the_levels_fail", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		fault := &impactFaultDB{}
		s, api := faultSetup(t, fault)

		created, err := s.pubs.CreatePublication(t.Context(), s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{Title: "Trouble"})
		r.NoError(err)

		fault.impactErr = errInjected

		_, err = s.pubs.UpdatePublication(t.Context(), s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{
				Components: components(set(api, models.ComponentImpactMajor)),
			})
		r.ErrorIs(err, errInjected)

		// A failed resolve leaves the entry open: the state and the levels
		// are one transaction.
		state := string(models.PublicationStateResolved)
		_, err = s.pubs.UpdatePublication(t.Context(), s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{State: &state})
		r.ErrorIs(err, errInjected)
		r.False(s.onlyPublication().IsResolved())
	})

	t.Run("a_failed_group_count_falls_back_to_the_incidents", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		s, _ := faultSetup(t, &impactFaultDB{countErr: errInjected})

		// The setup's service reads through the fault; the incident hook too.
		s.incidents.SetPublicationHook(s.pubs)

		members, core := s.addGroup("Core", 2)
		s.open(members[0])
		r.Equal(models.ComponentImpactMajor, s.openImpacts()[core.UID],
			"without the counts, the members with an incident are the whole group known")
	})
}
