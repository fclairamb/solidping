package incidentpublications_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
	"github.com/fclairamb/solidping/server/internal/handlers/statusupdates"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portImpactsPG is unique among the embedded-Postgres ports of the repo.
const portImpactsPG = 15879

// addResource creates a check shown on the page under a public name and
// returns its page resource.
func (s *delSetup) addResource(slug, publicName string) (*models.Check, *models.StatusPageResource) {
	s.t.Helper()

	ctx := s.t.Context()
	check := models.NewCheck(s.org.UID, slug, "http")
	require.NoError(s.t, s.db.CreateCheck(ctx, check))

	resource := models.NewStatusPageResource(s.section.UID, check.UID, 1)
	resource.PublicName = &publicName
	require.NoError(s.t, s.db.CreateStatusPageResource(ctx, resource))

	return check, resource
}

// addGroup creates a check group of n members shown on the page as ONE
// component, and returns the members and that component.
func (s *delSetup) addGroup(name string, members int) ([]*models.Check, *models.StatusPageResource) {
	s.t.Helper()

	ctx := s.t.Context()
	group := models.NewCheckGroup(s.org.UID, name, "group-"+s.org.Slug)
	require.NoError(s.t, s.db.CreateCheckGroup(ctx, group))

	checks := make([]*models.Check, 0, members)

	for idx := range members {
		check := models.NewCheck(s.org.UID, group.Slug+"-member-"+string(rune('a'+idx)), "http")
		check.CheckGroupUID = &group.UID
		require.NoError(s.t, s.db.CreateCheck(ctx, check))

		checks = append(checks, check)
	}

	resource := models.NewStatusPageGroupResource(s.section.UID, group.UID, 1)
	resource.PublicName = &name
	require.NoError(s.t, s.db.CreateStatusPageResource(ctx, resource))

	return checks, resource
}

// recover resolves an incident and runs the publication hook, as the state
// machine does.
func (s *delSetup) recover(incident *models.Incident) {
	s.t.Helper()

	s.resolveSilently(incident)

	resolved, err := s.db.GetIncident(s.t.Context(), s.org.UID, incident.UID)
	require.NoError(s.t, err)

	s.pubs.OnIncidentResolved(s.t.Context(), resolved)
	s.clk.Advance(time.Minute)
}

// openImpacts returns the page's current levels by resource UID.
func (s *delSetup) openImpacts() map[string]models.ComponentImpact {
	s.t.Helper()

	rows, err := s.db.ListOpenImpactsForPage(s.t.Context(), s.org.UID, s.page.UID)
	require.NoError(s.t, err)

	out := map[string]models.ComponentImpact{}
	for _, row := range rows {
		out[row.StatusPageResourceUID] = row.Impact
	}

	return out
}

func components(reqs ...incidentpublications.ComponentImpactRequest) []incidentpublications.ComponentImpactRequest {
	return reqs
}

func set(
	resource *models.StatusPageResource, impact models.ComponentImpact,
) incidentpublications.ComponentImpactRequest {
	return incidentpublications.ComponentImpactRequest{ResourceUID: resource.UID, Impact: string(impact)}
}

// runImpactScenarios is the spec's backend test list (2026-12-03-03), run on
// whichever database newDB builds.
//
//nolint:maintidx // the spec's scenarios, one subtest each.
func runImpactScenarios(t *testing.T, newDB func(t *testing.T) db.Service) {
	t.Helper()

	t.Run("hand_written_incident_on_two_components", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)
		ctx := t.Context()

		_, api := s.addResource("api", "API")
		_, web := s.addResource("web", "Website")

		body := "We are on it."
		created, err := s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title:        "API trouble",
				BodyMarkdown: &body,
				Components: components(
					set(api, models.ComponentImpactMajor),
					set(web, models.ComponentImpactDegraded),
				),
			})
		r.NoError(err)
		r.Nil(created.IncidentUID, "a hand-written incident needs no linked incident")
		r.Len(created.Components, 2)
		r.Equal("API", created.Components[0].Name, "worst first")
		r.Equal(models.ComponentImpactMajor, created.Components[0].Impact)
		r.NotNil(created.Components[0].SetBy, "a person set it")

		s.clk.Advance(time.Minute)

		// An update that only changes one impact, with no text.
		update, err := s.pubs.AppendUpdate(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.AppendUpdateRequest{
				Kind:       string(models.StatusUpdateKindMonitoring),
				Components: components(set(api, models.ComponentImpactDegraded)),
			})
		r.NoError(err)
		r.Equal([]incidentpublications.ComponentChangeResponse{{
			ResourceUID: api.UID, Name: "API",
			From: models.ComponentImpactMajor, To: models.ComponentImpactDegraded,
		}}, update.ComponentChanges)

		public, err := s.pubs.ListPublicIncidents(ctx, s.page, false)
		r.NoError(err)
		r.Len(public, 1)
		r.Len(public[0].Components, 2)

		for _, component := range public[0].Components {
			r.Equal(models.ComponentImpactDegraded, component.Impact)
		}

		r.ElementsMatch([]string{"API", "Website"}, public[0].AffectedResources)
		r.Len(public[0].Updates, 2)
		r.Len(public[0].Updates[0].ComponentChanges, 2, "the first update opened both")
		r.Equal(models.ComponentImpactOperational, public[0].Updates[0].ComponentChanges[0].From)
		r.Len(public[0].Updates[1].ComponentChanges, 1)
		r.Equal(models.ComponentImpactMajor, public[0].Updates[1].ComponentChanges[0].From)

		got, err := s.pubs.GetPublication(ctx, s.org.Slug, s.page.UID, created.UID)
		r.NoError(err)
		r.Len(got.Components, 2)
		r.Len(got.Updates[1].ComponentChanges, 1)

		// Removing a component through PATCH.
		patched, err := s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{
				Components: components(set(web, models.ComponentImpactOperational)),
			})
		r.NoError(err)
		r.Len(patched.Components, 1)
		r.Equal(api.UID, patched.Components[0].ResourceUID)

		listed, err := s.pubs.ListPublications(ctx, s.org.Slug, s.page.UID, incidentpublications.ListOptions{})
		r.NoError(err)
		r.Len(listed, 1)
		r.Len(listed[0].Components, 1)
	})

	t.Run("components_are_validated", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)
		ctx := t.Context()

		_, api := s.addResource("api", "API")

		// A resource of ANOTHER page of the same org.
		other := models.NewStatusPage(s.org.UID, "Other", "other")
		r.NoError(s.db.CreateStatusPage(ctx, other))
		otherSection := models.NewStatusPageSection(other.UID, "Other", "other", 1)
		r.NoError(s.db.CreateStatusPageSection(ctx, otherSection))
		otherCheck := models.NewCheck(s.org.UID, "other-check", "http")
		r.NoError(s.db.CreateCheck(ctx, otherCheck))
		foreign := models.NewStatusPageResource(otherSection.UID, otherCheck.UID, 1)
		r.NoError(s.db.CreateStatusPageResource(ctx, foreign))

		_, err := s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title: "Trouble", Components: components(set(foreign, models.ComponentImpactMajor)),
			})
		r.ErrorIs(err, incidentpublications.ErrResourceNotOnPage)
		r.Empty(s.publications(), "nothing is written for a refused request")

		_, err = s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title: "Trouble", Components: components(set(api, "on_fire")),
			})
		r.ErrorIs(err, incidentpublications.ErrInvalidImpact)

		created, err := s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{Title: "Trouble"})
		r.NoError(err)

		_, err = s.pubs.AppendUpdate(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.AppendUpdateRequest{
				Kind: "info", Components: components(set(foreign, models.ComponentImpactMajor)),
			})
		r.ErrorIs(err, incidentpublications.ErrResourceNotOnPage)

		_, err = s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{
				Components: components(set(foreign, models.ComponentImpactMajor)),
			})
		r.ErrorIs(err, incidentpublications.ErrResourceNotOnPage)

		_, err = s.pubs.AppendUpdate(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.AppendUpdateRequest{Kind: "info"})
		r.ErrorIs(err, incidentpublications.ErrBodyRequired, "no text and no change is still refused")

		r.Empty(s.openImpacts())
	})

	t.Run("resolving_closes_every_impact", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)
		ctx := t.Context()

		_, api := s.addResource("api", "API")
		_, web := s.addResource("web", "Website")

		created, err := s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title: "Trouble",
				Components: components(
					set(api, models.ComponentImpactMajor), set(web, models.ComponentImpactPartial),
				),
			})
		r.NoError(err)
		r.Len(s.openImpacts(), 2)

		s.clk.Advance(time.Minute)

		resolved, err := s.pubs.AppendUpdate(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
			&incidentpublications.AppendUpdateRequest{
				Kind: string(models.StatusUpdateKindResolved), BodyMarkdown: "All good.",
				// Ignored: a resolve closes everything.
				Components: components(set(api, models.ComponentImpactMajor)),
			})
		r.NoError(err)
		r.Len(resolved.ComponentChanges, 2)

		for _, change := range resolved.ComponentChanges {
			r.Equal(models.ComponentImpactOperational, change.To)
		}

		r.Empty(s.openImpacts())

		// The same through PATCH state=resolved.
		second, err := s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title: "More trouble", Components: components(set(web, models.ComponentImpactDegraded)),
			})
		r.NoError(err)
		r.Len(s.openImpacts(), 1)

		state := string(models.PublicationStateResolved)
		patched, err := s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, second.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{State: &state})
		r.NoError(err)
		r.Empty(patched.Components)
		r.Empty(s.openImpacts())

		// A publication born resolved drops its components.
		resolvedState := string(models.PublicationStateResolved)
		_, err = s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{
				Title: "Post-mortem", State: &resolvedState,
				Components: components(set(api, models.ComponentImpactMajor)),
			})
		r.NoError(err)
		r.Empty(s.openImpacts())
	})

	t.Run("auto_publish_on_a_group_follows_its_members", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)

		members, core := s.addGroup("Core", 2)

		first := s.open(members[0])
		r.Equal(models.ComponentImpactPartial, s.openImpacts()[core.UID], "one member of two down")

		second := s.open(members[1])
		r.Len(s.publications(), 1, "one public entry for the group")
		r.Equal(models.ComponentImpactMajor, s.openImpacts()[core.UID], "all members down")

		s.recover(first)
		r.Equal(models.ComponentImpactPartial, s.openImpacts()[core.UID], "one recovered")
		r.False(s.onlyPublication().IsResolved())

		s.recover(second)
		r.Empty(s.openImpacts(), "all recovered: the impact closes")
		r.True(s.onlyPublication().IsResolved(), "and the entry resolves under if_untouched")
	})

	t.Run("a_persons_impact_survives_the_automation", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)
		ctx := t.Context()

		members, core := s.addGroup("Core", 2)
		apiCheck, api := s.addResource("api", "API")

		first := s.open(members[0])
		pub := s.onlyPublication()

		// A person declares the group degraded, and adds the API.
		_, err := s.pubs.UpdatePublication(ctx, s.org.Slug, s.page.UID, pub.UID, s.userUID,
			&incidentpublications.UpdatePublicationRequest{
				Components: components(
					set(core, models.ComponentImpactDegraded), set(api, models.ComponentImpactMajor),
				),
			})
		r.NoError(err)

		// Escalation: the automation would say major outage.
		second := s.open(members[1])
		r.Equal(models.ComponentImpactDegraded, s.openImpacts()[core.UID])

		// Recovery: the automation would close it.
		s.recover(first)
		s.recover(second)
		r.Equal(models.ComponentImpactDegraded, s.openImpacts()[core.UID])
		r.Equal(models.ComponentImpactMajor, s.openImpacts()[api.UID])
		r.False(s.onlyPublication().IsResolved(), "a touched entry stays open under if_untouched")

		_ = apiCheck
	})

	t.Run("a_direct_check_is_a_major_outage_and_relapses", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveNever)

		check, api := s.addResource("api", "API")

		incident := s.open(check)
		r.Equal(models.ComponentImpactMajor, s.openImpacts()[api.UID])

		// auto_resolve never: the entry stays, the automation's level closes.
		s.recover(incident)
		r.False(s.onlyPublication().IsResolved())
		r.Empty(s.openImpacts())

		// A relapse on the still-open entry brings the level back.
		active := models.IncidentStateActive
		r.NoError(s.db.UpdateIncident(t.Context(), incident.UID, &models.IncidentUpdate{State: &active}))
		reopened, err := s.db.GetIncident(t.Context(), s.org.UID, incident.UID)
		r.NoError(err)
		s.pubs.OnIncidentReopened(t.Context(), reopened)
		r.Equal(models.ComponentImpactMajor, s.openImpacts()[api.UID])
	})

	t.Run("a_deleted_check_closes_its_impacts", func(t *testing.T) {
		r := require.New(t)
		s := newDelSetup(t, newDB(t), models.AutoResolveIfUntouched)

		check, api := s.addResource("api", "API")
		s.open(check)
		r.Equal(models.ComponentImpactMajor, s.openImpacts()[api.UID])

		s.deleteCheck(check)
		r.True(s.onlyPublication().IsResolved())
		r.Empty(s.openImpacts())
	})
}

//nolint:tparallel // the scenarios are shared with the Postgres variant, whose subtests share one database.
func TestPublicationComponentImpacts(t *testing.T) {
	t.Parallel()

	runImpactScenarios(t, func(t *testing.T) db.Service {
		t.Helper()

		dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
		require.NoError(t, err)
		require.NoError(t, dbSvc.Initialize(t.Context()))
		t.Cleanup(func() { _ = dbSvc.Close() })

		return dbSvc
	})
}

//nolint:tparallel // the subtests share one embedded Postgres database.
func TestPublicationComponentImpacts_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()

	dbSvc, err := postgres.New(ctx, &postgres.Config{
		Embedded: true,
		Port:     portImpactsPG,
		RunMode:  "test",
	})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}
	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runImpactScenarios(t, func(*testing.T) db.Service { return dbSvc })
	runImpactCallerScenarios(t, func(*testing.T) db.Service { return dbSvc })
}

// TestImpactWebhooksAndSubscriberMail: the outgoing webhooks and the
// subscriber event carry the components and their changes.
func TestImpactWebhooksAndSubscriberMail(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	s := newDelSetup(t, dbSvc, models.AutoResolveIfUntouched)
	ctx := t.Context()

	conn := models.NewIntegration(s.org.UID, models.ConnectionTypeWebhook, "Ops webhook")
	conn.Settings["url"] = "https://hooks.acme.com/solidping"
	r.NoError(dbSvc.CreateChannel(ctx, conn))

	s.pubs.SetJobsService(jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil))

	mail := newCountingNotifier()
	s.pubs.SetSubscriberNotifier(mail)

	_, api := s.addResource("api", "API")

	body := "Investigating."
	created, err := s.pubs.CreatePublication(ctx, s.org.Slug, s.page.UID, s.userUID,
		&incidentpublications.CreatePublicationRequest{
			Title: "API trouble", BodyMarkdown: &body,
			Components: components(set(api, models.ComponentImpactMajor)),
		})
	r.NoError(err)

	_, err = s.pubs.AppendUpdate(ctx, s.org.Slug, s.page.UID, created.UID, s.userUID,
		&incidentpublications.AppendUpdateRequest{
			Kind: "identified", BodyMarkdown: "Found it.",
			Components: components(set(api, models.ComponentImpactDegraded)),
		})
	r.NoError(err)

	sent := enqueuedWebhooks(t, dbSvc, s.org.UID)
	r.Len(sent, 2)
	r.NotEmpty(sent[0].Body["components"], "the published event lists the components")

	changes, ok := sent[1].Body["componentChanges"].([]any)
	r.True(ok, "the update event carries its changes")
	r.Len(changes, 1)
	change, ok := changes[0].(map[string]any)
	r.True(ok)
	r.Equal("API", change["name"])
	r.Equal("major_outage", change["from"])
	r.Equal("degraded_performance", change["to"])

	events := mail.drain()
	r.Len(events, 2)

	byCount := map[int]*statusupdates.SubscriberUpdateEvent{}
	for _, event := range events {
		byCount[event.IncidentUpdateCount] = event
	}

	r.Equal([]statusupdates.ComponentChange{{Name: "API", From: "operational", To: "major_outage"}},
		byCount[0].ComponentChanges)
	r.Equal([]statusupdates.ComponentChange{{Name: "API", To: "major_outage"}}, byCount[0].Components)
	r.Equal([]statusupdates.ComponentChange{{Name: "API", From: "major_outage", To: "degraded_performance"}},
		byCount[1].ComponentChanges)
}
