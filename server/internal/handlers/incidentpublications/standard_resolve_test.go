package incidentpublications_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidentpublications"
)

func newStandardResolveSetup(t *testing.T) *delSetup {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	require.NoError(t, dbSvc.Initialize(t.Context()))

	return newDelSetup(t, dbSvc, models.AutoResolveIfUntouched)
}

func (s *delSetup) setCheckStatus(check *models.Check, status models.CheckStatus) {
	s.t.Helper()

	require.NoError(s.t, s.db.UpdateCheckStatusAndClocks(
		s.t.Context(), check.UID, status, 1, nil, models.IncidentClockUpdate{}))
}

// resolveWithoutText is what the dashboard's one-click resolve sends.
func (s *delSetup) resolveWithoutText(pubUID string) (incidentpublications.PublicationUpdateResponse, error) {
	s.t.Helper()

	return s.pubs.AppendUpdate(s.t.Context(), s.org.Slug, s.page.UID, pubUID, s.userUID,
		&incidentpublications.AppendUpdateRequest{Kind: string(models.StatusUpdateKindResolved)})
}

// A `resolved` update without a body posts the standard message in the page's
// language, and only claims a recovery the check confirms.
func TestResolveWithoutBodyPostsTheStandardMessage(t *testing.T) {
	t.Parallel()

	t.Run("recovered_check_is_named", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		s := newStandardResolveSetup(t)

		check := s.addCheck("payments-api", "Payments API", nil)
		incident := s.open(check)
		pub := s.onlyPublication()
		s.touch(pub)
		s.recover(incident)
		s.setCheckStatus(check, models.CheckStatusUp)
		r.False(s.onlyPublication().IsResolved(), "precondition: an edited entry stays open")

		update, err := s.resolveWithoutText(pub.UID)
		r.NoError(err)
		r.Equal("Payments API has recovered", update.Title)
		r.Equal("Payments API is operating normally again. This incident is resolved.", update.BodyMarkdown)
		r.NotNil(update.BodyI18n, "visitors read it in their own language")
		r.True(s.onlyPublication().IsResolved())

		_, err = s.resolveWithoutText(pub.UID)
		r.ErrorIs(err, incidentpublications.ErrBodyRequired, "a resolved entry gets no second message")
	})

	t.Run("failing_check_claims_no_recovery", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		s := newStandardResolveSetup(t)

		check := s.addCheck("payments-api", "Payments API", nil)
		s.open(check)
		s.setCheckStatus(check, models.CheckStatusDown)

		update, err := s.resolveWithoutText(s.onlyPublication().UID)
		r.NoError(err)
		r.Equal("This incident is resolved.", update.BodyMarkdown)
	})

	t.Run("free_form_entry_in_the_page_language", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		s := newStandardResolveSetup(t)

		language := "fr"
		r.NoError(s.db.UpdateStatusPage(t.Context(), s.page.UID, &models.StatusPageUpdate{Language: &language}))

		created, err := s.pubs.CreatePublication(t.Context(), s.org.Slug, s.page.UID, s.userUID,
			&incidentpublications.CreatePublicationRequest{Title: "Incident réseau"})
		r.NoError(err)

		update, err := s.resolveWithoutText(created.UID)
		r.NoError(err)
		r.Equal("Incident réseau", update.Title)
		r.Equal("L'incident est résolu.", update.BodyMarkdown)
	})

	t.Run("other_kinds_still_need_a_body", func(t *testing.T) {
		t.Parallel()

		s := newStandardResolveSetup(t)
		s.open(s.addCheck("payments-api", "Payments API", nil))

		_, err := s.pubs.AppendUpdate(t.Context(), s.org.Slug, s.page.UID, s.onlyPublication().UID, s.userUID,
			&incidentpublications.AppendUpdateRequest{Kind: string(models.StatusUpdateKindMonitoring)})
		require.ErrorIs(t, err, incidentpublications.ErrBodyRequired)
	})
}

// A group entry whose own incident recovered is not stale while it still
// covers a member that is down: offering to close it would hide a live outage.
func TestStaleIgnoresAnEntryCoveringADownMember(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	s := newStandardResolveSetup(t)

	group := models.NewCheckGroup(s.org.UID, "Payments platform", "payments-platform")
	r.NoError(s.db.CreateCheckGroup(t.Context(), group))

	first := s.open(s.addCheck("payments-api", "Payments API", &group.UID))
	second := s.open(s.addCheck("payments-worker", "Payments worker", &group.UID))
	pub := s.onlyPublication()

	stale := func() bool {
		got, err := s.pubs.GetPublication(t.Context(), s.org.Slug, s.page.UID, pub.UID)
		r.NoError(err)

		return got.Stale
	}

	s.resolveSilently(first)
	r.False(stale(), "the worker is still down")

	s.resolveSilently(second)
	r.True(stale())
}
