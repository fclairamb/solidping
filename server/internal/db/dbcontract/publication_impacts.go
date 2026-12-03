package dbcontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runPublicationImpacts covers SetPublicationImpacts (spec 2026-12-03-03):
// open/close semantics, the same-level no-op, operational closing, the
// automation's respect of a person's level, the status update written in the
// same transaction, and the partial unique index.
//
//nolint:funlen // one scenario, read top to bottom.
func runPublicationImpacts(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	checkB := models.NewCheck(fix.org.UID, "impact-check-b", "http")
	must.NoError(svc.CreateCheck(ctx, checkB))

	page := models.NewStatusPage(fix.org.UID, "Impacts", "impacts")
	section := models.NewStatusPageSection(page.UID, "Core", "core", 0)
	resA := models.NewStatusPageResource(section.UID, fix.check.UID, 0)
	resB := models.NewStatusPageResource(section.UID, checkB.UID, 1)
	must.NoError(svc.CreateStatusPageWithDefaultSection(ctx, page, section, []*models.StatusPageResource{resA, resB}))

	now := time.Now().UTC().Truncate(time.Second)
	pub := models.NewIncidentPublication(fix.org.UID, page.UID, "API trouble", now)
	must.NoError(svc.CreateIncidentPublication(ctx, pub))

	user := fix.user.UID

	// Two components opened by a person, with the update in the same transaction.
	update := models.NewStatusUpdate(fix.org.UID, page.UID, user)
	update.Kind = models.StatusUpdateKindInvestigating
	update.Title = "API trouble"
	update.IncidentPublicationUID = &pub.UID

	transitions, err := svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resA.UID, Impact: models.ComponentImpactMajor},
		{ResourceUID: resB.UID, Impact: models.ComponentImpactDegraded},
	}, models.ImpactWriteOptions{At: now, SetByUID: &user, StatusUpdate: update})
	must.NoError(err)
	must.Equal([]models.ImpactTransition{
		{ResourceUID: resA.UID, From: models.ComponentImpactOperational, To: models.ComponentImpactMajor},
		{ResourceUID: resB.UID, From: models.ComponentImpactOperational, To: models.ComponentImpactDegraded},
	}, transitions)

	written, err := svc.GetStatusUpdateByUID(ctx, update.UID)
	must.NoError(err)
	must.Equal(update.UID, written.UID)

	// Same level: no-op.
	transitions, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resA.UID, Impact: models.ComponentImpactMajor},
	}, models.ImpactWriteOptions{At: now.Add(time.Minute), SetByUID: &user})
	must.NoError(err)
	must.Empty(transitions)

	// The automation leaves a person's level alone.
	transitions, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resA.UID, Impact: models.ComponentImpactOperational},
	}, models.ImpactWriteOptions{At: now.Add(time.Minute), AutomaticOnly: true})
	must.NoError(err)
	must.Empty(transitions)

	// A change closes the open row and opens the next one.
	transitions, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resA.UID, Impact: models.ComponentImpactPartial},
	}, models.ImpactWriteOptions{At: now.Add(2 * time.Minute), SetByUID: &user})
	must.NoError(err)
	must.Equal([]models.ImpactTransition{
		{ResourceUID: resA.UID, From: models.ComponentImpactMajor, To: models.ComponentImpactPartial},
	}, transitions)

	open, err := svc.ListOpenImpactsForPage(ctx, fix.org.UID, page.UID)
	must.NoError(err)
	must.Len(open, 2)

	// Operational closes the open row.
	transitions, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resB.UID, Impact: models.ComponentImpactOperational},
	}, models.ImpactWriteOptions{At: now.Add(3 * time.Minute), SetByUID: &user})
	must.NoError(err)
	must.Len(transitions, 1)

	open, err = svc.ListOpenImpactsForPage(ctx, fix.org.UID, page.UID)
	must.NoError(err)
	must.Len(open, 1)
	must.Equal(resA.UID, open[0].StatusPageResourceUID)
	must.Equal(models.ComponentImpactPartial, open[0].Impact)

	// An invalid level is refused.
	_, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resB.UID, Impact: "bogus"},
	}, models.ImpactWriteOptions{At: now})
	must.Error(err)

	// The partial unique index refuses a second open row.
	dup := models.NewIncidentPublicationImpact(fix.org.UID, pub.UID, resA.UID, models.ComponentImpactMajor, now)
	_, err = svc.DB().NewInsert().Model(dup).Exec(ctx)
	must.Error(err)

	// CloseAll closes everything, a person's level included.
	transitions, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, nil,
		models.ImpactWriteOptions{At: now.Add(4 * time.Minute), CloseAll: true, AutomaticOnly: true})
	must.NoError(err)
	must.Equal([]models.ImpactTransition{
		{ResourceUID: resA.UID, From: models.ComponentImpactPartial, To: models.ComponentImpactOperational},
	}, transitions)

	history, err := svc.ListPublicationImpacts(ctx, fix.org.UID, pub.UID)
	must.NoError(err)
	must.Len(history, 5)

	for _, row := range history {
		must.NotNil(row.EndedAt, "every row is closed once the publication is cleared")
	}

	must.Equal(&update.UID, history[0].StatusUpdateUID)

	// A resolved publication's impacts no longer show on the page.
	reopen := models.NewIncidentPublicationImpact(fix.org.UID, pub.UID, resB.UID, models.ComponentImpactMajor, now)
	reopen.UID = uuid.NewString()
	_, err = svc.DB().NewInsert().Model(reopen).Exec(ctx)
	must.NoError(err)

	resolved := models.PublicationStateResolved
	must.NoError(svc.UpdateIncidentPublication(ctx, pub.UID, &models.IncidentPublicationUpdate{
		PublicState: &resolved, ResolvedAt: &now,
	}))

	open, err = svc.ListOpenImpactsForPage(ctx, fix.org.UID, page.UID)
	must.NoError(err)
	must.Empty(open)

	runPublicationImpactsResolve(t, fix, page.UID, resA.UID)
}

// runPublicationImpactsResolve covers a caller without a user and a resolve
// written with its impacts in one transaction.
//
//nolint:funlen // one scenario, read top to bottom.
func runPublicationImpactsResolve(t *testing.T, fix *fixture, pageUID, resourceUID string) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	now := time.Now().UTC().Truncate(time.Second)
	pub := models.NewIncidentPublication(fix.org.UID, pageUID, "Token trouble", now)
	must.NoError(svc.CreateIncidentPublication(ctx, pub))

	// A caller without a user: set_by is stamped, set_by_uid stays NULL.
	token := models.ImpactSetByAPIToken
	_, err := svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resourceUID, Impact: models.ComponentImpactDegraded},
	}, models.ImpactWriteOptions{At: now, SetBy: &token})
	must.NoError(err)

	rows, err := svc.ListPublicationImpacts(ctx, fix.org.UID, pub.UID)
	must.NoError(err)
	must.Len(rows, 1)
	must.Nil(rows[0].SetByUID)
	must.Equal(&token, rows[0].SetBy)

	// The automation leaves the token's level alone.
	transitions, err := svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resourceUID, Impact: models.ComponentImpactMajor},
	}, models.ImpactWriteOptions{At: now.Add(time.Minute), AutomaticOnly: true})
	must.NoError(err)
	must.Empty(transitions)

	// Resolving: the state change, the update and the closed levels are one
	// write, and the closed level points at the update.
	resolved := models.PublicationStateResolved
	resolvedAt := now.Add(2 * time.Minute)
	update := models.NewStatusUpdate(fix.org.UID, pageUID, "")
	update.Kind = models.StatusUpdateKindResolved
	update.Title = "Token trouble"
	update.IncidentPublicationUID = &pub.UID

	transitions, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, nil, models.ImpactWriteOptions{
		At: resolvedAt, SetBy: &token, CloseAll: true, StatusUpdate: update, StatusUpdateOnlyIfChanged: true,
		Publication: &models.IncidentPublicationUpdate{PublicState: &resolved, ResolvedAt: &resolvedAt},
	})
	must.NoError(err)
	must.Len(transitions, 1)

	stored, err := svc.GetIncidentPublication(ctx, fix.org.UID, pub.UID)
	must.NoError(err)
	must.Equal(resolved, stored.PublicState)
	must.NotNil(stored.ResolvedAt)

	_, err = svc.GetStatusUpdateByUID(ctx, update.UID)
	must.NoError(err)

	rows, err = svc.ListPublicationImpacts(ctx, fix.org.UID, pub.UID)
	must.NoError(err)
	must.Len(rows, 2)
	must.Equal(&update.UID, rows[1].StatusUpdateUID)

	// Nothing left to close: the update is not written.
	again := models.NewStatusUpdate(fix.org.UID, pageUID, "")
	again.Kind = models.StatusUpdateKindResolved
	again.Title = "Token trouble"
	again.IncidentPublicationUID = &pub.UID

	transitions, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, nil, models.ImpactWriteOptions{
		At: resolvedAt, CloseAll: true, StatusUpdate: again, StatusUpdateOnlyIfChanged: true,
	})
	must.NoError(err)
	must.Empty(transitions)

	_, err = svc.GetStatusUpdateByUID(ctx, again.UID)
	must.Error(err)

	// A failing step rolls the whole write back: a refused state, or an
	// update that cannot be inserted (already written).
	bogus := models.PublicationState("bogus")
	_, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, nil, models.ImpactWriteOptions{
		At: resolvedAt, CloseAll: true,
		Publication: &models.IncidentPublicationUpdate{PublicState: &bogus},
	})
	must.Error(err)

	_, err = svc.SetPublicationImpacts(ctx, fix.org.UID, pub.UID, []models.ImpactChange{
		{ResourceUID: resourceUID, Impact: models.ComponentImpactMajor},
	}, models.ImpactWriteOptions{At: resolvedAt, SetBy: &token, StatusUpdate: update})
	must.Error(err)

	rows, err = svc.ListPublicationImpacts(ctx, fix.org.UID, pub.UID)
	must.NoError(err)
	must.Len(rows, 2, "nothing written by the failed calls")
}
