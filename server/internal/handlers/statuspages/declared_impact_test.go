package statuspages

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/badges"
)

// findResource returns the rendered resource with the given UID, or the one
// at 100 % uptime (the Healthy check of buildAggregatePage) when uid is empty.
func findResource(t *testing.T, view StatusPageResponse, uid string) StatusPageResourceResponse {
	t.Helper()

	for _, section := range view.Sections {
		for _, resource := range section.Resources {
			if resource.UID == uid {
				return resource
			}

			if uid == "" && resource.Availability != nil && resource.Availability.OverallAvailabilityPct != nil &&
				*resource.Availability.OverallAvailabilityPct == 100 {
				return resource
			}
		}
	}

	require.Failf(t, "resource not found", "no rendered resource %q", uid)

	return StatusPageResourceResponse{}
}

// TestDeclaredImpactReplacesTheLiveStatus (spec 2026-12-03-03): while a
// publication is open, the component list and the rollup use the declared
// impact; once it resolves, the live status again. Uptime never moves.
//
//nolint:funlen // one scenario, read top to bottom.
func TestDeclaredImpactReplacesTheLiveStatus(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	ctx, svc, org := setupStatusPagesTest(t)
	buildAggregatePage(ctx, t, svc, org, true)

	page, err := svc.db.GetStatusPageBySlug(ctx, org.UID, testPublicSlug)
	r.NoError(err)

	// The Healthy check is up.
	before, err := svc.ViewStatusPage(ctx, org.Slug, testPublicSlug, AllViewOptions())
	r.NoError(err)

	healthy := findResource(t, before, "")
	r.Nil(healthy.Impact)
	r.NotNil(healthy.Availability)
	r.NotNil(healthy.Availability.OverallAvailabilityPct)

	pub := models.NewIncidentPublication(org.UID, page.UID, "API trouble", time.Now())
	r.NoError(svc.db.CreateIncidentPublication(ctx, pub))

	declare := func(impact models.ComponentImpact) {
		t.Helper()

		_, setErr := svc.db.SetPublicationImpacts(ctx, org.UID, pub.UID, []models.ImpactChange{
			{ResourceUID: healthy.UID, Impact: impact},
		}, models.ImpactWriteOptions{At: time.Now()})
		r.NoError(setErr)
		svc.Invalidate(page.UID)
	}

	declare(models.ComponentImpactMajor)

	during, err := svc.ViewStatusPage(ctx, org.Slug, testPublicSlug, AllViewOptions())
	r.NoError(err)

	declared := findResource(t, during, healthy.UID)
	r.NotNil(declared.Impact)
	r.Equal(models.ComponentImpactMajor, *declared.Impact)
	r.Equal(healthy.Check.Status, declared.Check.Status, "check.status stays the live value")
	r.Equal(string(models.PageStatusDown), during.OverallStatus)
	r.Equal(1, during.StatusCounts.Down)

	// No uptime number moves.
	r.InDelta(*healthy.Availability.OverallAvailabilityPct, *declared.Availability.OverallAvailabilityPct, 0)
	r.InDelta(*before.OverallAvailabilityPct, *during.OverallAvailabilityPct, 0)
	r.Equal(healthy.Availability.DailyAvailability, declared.Availability.DailyAvailability)

	// Partial outage rolls up to `partial`, on the summary and the badge too.
	declare(models.ComponentImpactPartial)

	partial, err := svc.ViewStatusPage(ctx, org.Slug, testPublicSlug, AllViewOptions())
	r.NoError(err)
	r.Equal(string(models.PageStatusPartial), partial.OverallStatus)
	r.Equal(1, partial.StatusCounts.Partial)

	summary, err := svc.ViewStatusPageSummary(ctx, org.Slug, testPublicSlug)
	r.NoError(err)
	r.Equal(models.PageStatusPartial, summary.Status)
	r.Equal(1, summary.Counts.Partial)
	r.InDelta(*before.OverallAvailabilityPct, *summary.OverallAvailabilityPct, 0)
	r.Equal(badges.ColorOrange, pageBadgeColor(models.PageStatusPartial))

	// A second open publication declaring less does not lower it: worst wins.
	other := models.NewIncidentPublication(org.UID, page.UID, "Other", time.Now())
	r.NoError(svc.db.CreateIncidentPublication(ctx, other))
	_, err = svc.db.SetPublicationImpacts(ctx, org.UID, other.UID, []models.ImpactChange{
		{ResourceUID: healthy.UID, Impact: models.ComponentImpactDegraded},
	}, models.ImpactWriteOptions{At: time.Now()})
	r.NoError(err)
	svc.Invalidate(page.UID)

	worst, err := svc.ViewStatusPage(ctx, org.Slug, testPublicSlug, AllViewOptions())
	r.NoError(err)
	r.Equal(models.ComponentImpactPartial, *findResource(t, worst, healthy.UID).Impact)

	// Once every publication is resolved, the live status is back.
	now := time.Now()
	resolved := models.PublicationStateResolved

	for _, uid := range []string{pub.UID, other.UID} {
		r.NoError(svc.db.UpdateIncidentPublication(ctx, uid, &models.IncidentPublicationUpdate{
			PublicState: &resolved, ResolvedAt: &now,
		}))
	}

	svc.Invalidate(page.UID)

	after, err := svc.ViewStatusPage(ctx, org.Slug, testPublicSlug, AllViewOptions())
	r.NoError(err)
	r.Nil(findResource(t, after, healthy.UID).Impact)
	r.Equal(before.OverallStatus, after.OverallStatus)
}
