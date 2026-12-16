package checks_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// First-boot samples in the checks API (spec 2026-12-16-21).

func createSample(t *testing.T, dbSvc db.Service, orgUID, slug string, state *string) *models.Check {
	t.Helper()

	check := models.NewCheck(orgUID, slug, "http")
	check.Config = models.JSONMap{"url": "https://" + slug + ".acme.com"}
	check.SampleState = state
	check.Enabled = state == nil || *state != models.SampleStateUnavailable
	require.NoError(t, dbSvc.CreateCheck(t.Context(), check))

	return check
}

func sampleStateOf(t *testing.T, dbSvc db.Service, check *models.Check) *string {
	t.Helper()

	reloaded, err := dbSvc.GetCheck(t.Context(), check.OrganizationUID, check.UID)
	require.NoError(t, err)

	return reloaded.SampleState
}

func TestSampleMarkerOnUpdate(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, dbSvc, org := newStatsService(t, "samples-update")

	pending := models.SampleStatePending

	// A rename and an identical config keep the marker.
	renamed := createSample(t, dbSvc, org.UID, "sample-rename", &pending)
	name := "Renamed"
	sameURL := map[string]any{"url": "https://sample-rename.acme.com"}
	resp, err := svc.UpdateCheck(ctx, org.Slug, renamed.UID, &checks.UpdateCheckRequest{Name: &name, Config: &sameURL})
	r.NoError(err)
	r.True(resp.Sample)
	r.Equal(models.SampleStatePending, *resp.SampleState)

	// A config change makes it the user's check.
	edited := createSample(t, dbSvc, org.UID, "sample-edit", &pending)
	newURL := map[string]any{"url": "https://other.acme.com"}
	resp, err = svc.UpdateCheck(ctx, org.Slug, edited.UID, &checks.UpdateCheckRequest{Config: &newURL})
	r.NoError(err)
	r.False(resp.Sample)
	r.Nil(resp.SampleState)

	// "sample": false keeps it.
	kept := createSample(t, dbSvc, org.UID, "sample-keep", &pending)
	no := false
	_, err = svc.UpdateCheck(ctx, org.Slug, kept.UID, &checks.UpdateCheckRequest{Sample: &no})
	r.NoError(err)
	r.Nil(sampleStateOf(t, dbSvc, kept))

	// ... and is a no-op on an ordinary check.
	ordinary := createSample(t, dbSvc, org.UID, "ordinary", nil)
	_, err = svc.UpdateCheck(ctx, org.Slug, ordinary.UID, &checks.UpdateCheckRequest{Sample: &no})
	r.NoError(err)
	r.Nil(sampleStateOf(t, dbSvc, ordinary))

	// "sample": true is refused.
	yes := true
	_, err = svc.UpdateCheck(ctx, org.Slug, ordinary.UID, &checks.UpdateCheckRequest{Sample: &yes})
	r.Error(err)

	// Disabling a pending sample by hand changes nothing to the marker.
	disabled := createSample(t, dbSvc, org.UID, "sample-disable", &pending)
	off := false
	_, err = svc.UpdateCheck(ctx, org.Slug, disabled.UID, &checks.UpdateCheckRequest{Enabled: &off})
	r.NoError(err)
	r.Equal(models.SampleStatePending, *sampleStateOf(t, dbSvc, disabled))
}

func TestEnablingUnavailableSampleMakesItPending(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, dbSvc, org := newStatsService(t, "samples-retry")

	unavailable := models.SampleStateUnavailable
	check := createSample(t, dbSvc, org.UID, "sample-retry", &unavailable)

	on := true
	resp, err := svc.UpdateCheck(ctx, org.Slug, check.UID, &checks.UpdateCheckRequest{Enabled: &on})
	r.NoError(err)
	r.True(*resp.Enabled)
	r.Equal(models.SampleStatePending, *resp.SampleState)

	jobs, err := dbSvc.ListCheckJobsByCheckUID(ctx, check.UID)
	r.NoError(err)
	r.NotEmpty(jobs, "the enable path recreates the jobs")
}

func TestBulkSampleUpdates(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, dbSvc, org := newStatsService(t, "samples-bulk")

	pending := models.SampleStatePending
	unavailable := models.SampleStateUnavailable
	first := createSample(t, dbSvc, org.UID, "sample-a", &pending)
	second := createSample(t, dbSvc, org.UID, "sample-b", &pending)
	paused := createSample(t, dbSvc, org.UID, "sample-c", &unavailable)

	resp, err := svc.BulkUpdateChecks(ctx, org.Slug,
		bulkRequest([]string{first.UID, second.UID}, `{"sample": false}`, false))
	r.NoError(err)
	r.Empty(resp.Skipped)
	r.Nil(sampleStateOf(t, dbSvc, first))
	r.Nil(sampleStateOf(t, dbSvc, second))

	resp, err = svc.BulkUpdateChecks(ctx, org.Slug, bulkRequest([]string{paused.UID}, `{"enabled": true}`, false))
	r.NoError(err)
	r.Empty(resp.Skipped)
	r.Equal(models.SampleStatePending, *sampleStateOf(t, dbSvc, paused))

	resp, err = svc.BulkUpdateChecks(ctx, org.Slug, bulkRequest([]string{paused.UID}, `{"sample": true}`, false))
	r.NoError(err)
	r.Len(resp.Skipped, 1)
	r.Equal(checks.BulkUpdateSkipRejected, resp.Skipped[0].Reason)
}

func TestCloneAndExportCarryNoSampleMarker(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, dbSvc, org := newStatsService(t, "samples-clone")

	pending := models.SampleStatePending
	check := createSample(t, dbSvc, org.UID, "sample-clone", &pending)

	clone, err := svc.CloneCheck(ctx, org.Slug, check.UID, &checks.CloneCheckRequest{})
	r.NoError(err)
	r.False(clone.Sample)
	r.Nil(clone.SampleState)

	doc, err := svc.ExportChecks(ctx, org.Slug, checks.ListChecksOptions{})
	r.NoError(err)
	raw, err := json.Marshal(doc)
	r.NoError(err)
	r.Contains(string(raw), "sample-clone")
	r.NotContains(string(raw), "sampleState")
	r.NotContains(string(raw), `"sample"`)
}

func TestSampleListFilterAndStats(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	svc, dbSvc, org := newStatsService(t, "samples-list")

	pending := models.SampleStatePending
	ok := models.SampleStateOK
	unavailable := models.SampleStateUnavailable
	createSample(t, dbSvc, org.UID, "sample-pending", &pending)
	createSample(t, dbSvc, org.UID, "sample-ok", &ok)
	createSample(t, dbSvc, org.UID, "sample-unavailable", &unavailable)
	createSample(t, dbSvc, org.UID, "ordinary", nil)

	stats, err := svc.GetCheckStats(ctx, org.Slug)
	r.NoError(err)
	r.Equal(4, stats.Total)
	r.Equal(3, stats.Samples)

	handler := checks.NewHandler(svc, &config.Config{})
	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/checks")
	group.GET("", handler.ListChecks)
	group.PATCH("/:checkUid", handler.UpdateCheck)

	list := func(query string) (int, []checks.CheckResponse) {
		req := httptest.NewRequestWithContext(
			ctx, http.MethodGet, "/api/v1/orgs/"+org.Slug+"/checks"+query, http.NoBody)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		var body checks.ListChecksResponse
		_ = json.Unmarshal(rec.Body.Bytes(), &body)

		return rec.Code, body.Data
	}

	code, data := list("?sample=true")
	r.Equal(http.StatusOK, code)
	r.Len(data, 3)

	for _, item := range data {
		r.True(item.Sample)
		r.NotNil(item.SampleState)
	}

	code, data = list("?sample=false")
	r.Equal(http.StatusOK, code)
	r.Len(data, 1)
	r.Equal("ordinary", *data[0].Slug)
	r.False(data[0].Sample)

	code, _ = list("?sample=maybe")
	r.Equal(http.StatusBadRequest, code)

	// PATCH "sample": true is a VALIDATION_ERROR on the sample field.
	req := httptest.NewRequestWithContext(ctx, http.MethodPatch,
		"/api/v1/orgs/"+org.Slug+"/checks/"+data[0].UID, strings.NewReader(`{"sample": true}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	r.Equal(http.StatusBadRequest, rec.Code)
	r.Contains(rec.Body.String(), "VALIDATION_ERROR")
	r.Contains(rec.Body.String(), `"name":"sample"`)
}

// countingAvailabilityDB counts the reads of the samples' own availability.
type countingAvailabilityDB struct {
	db.Service

	checksAvailability atomic.Int32
	listErr            error
	availabilityErr    error
}

func (c *countingAvailabilityDB) ListNeverWorkedSampleUIDs(ctx context.Context, orgUID string) ([]string, error) {
	if c.listErr != nil {
		return nil, c.listErr
	}

	return c.Service.ListNeverWorkedSampleUIDs(ctx, orgUID)
}

func (c *countingAvailabilityDB) GetChecksAvailability(
	ctx context.Context, orgUID string, checkUIDs []string, now time.Time, windows []time.Duration,
) ([]models.AvailabilityCounts, error) {
	c.checksAvailability.Add(1)

	if c.availabilityErr != nil {
		return nil, c.availabilityErr
	}

	return c.Service.GetChecksAvailability(ctx, orgUID, checkUIDs, now, windows)
}

// runSampleAvailabilityScenario: nine checks at 100 % and one pending sample
// with only failures read 100 %; the same failures on an ordinary check lower
// the figure; a paused or deleted sample still does not count, and a kept one
// counts in full.
func runSampleAvailabilityScenario(t *testing.T, dbSvc db.Service, orgSlug string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	org := models.NewOrganization(orgSlug, "Samples Availability")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	counting := &countingAvailabilityDB{Service: dbSvc}
	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	svc := checks.NewService(counting, notifier.NewLocalEventNotifier(), disabledCreds(t), entSvc)
	checks.SetCheckStatsTTLForTest(svc, time.Nanosecond)

	now := time.Now().UTC()
	checks.SetRegionHealthNowForTest(svc, func() time.Time { return now })

	for idx := range 9 {
		healthy := createSample(t, dbSvc, org.UID, orgSlug+"-ok-"+string(rune('a'+idx)), nil)
		seedRawResult(ctx, t, dbSvc, org.UID, healthy.UID, models.ResultStatusUp, now.Add(-time.Hour))
	}

	availability := func() float64 {
		stats, err := svc.GetCheckStats(ctx, org.Slug)
		r.NoError(err)
		r.NotNil(stats.Availability24h)
		r.NotNil(stats.Availability7d)
		r.NotNil(stats.Availability30d)

		return *stats.Availability24h
	}

	r.InDelta(100.0, availability(), 0.001)
	r.Zero(counting.checksAvailability.Load(), "an org without samples reads no extra results")

	pending := models.SampleStatePending
	sample := createSample(t, dbSvc, org.UID, orgSlug+"-sample", &pending)

	for minute := range 3 {
		seedRawResult(ctx, t, dbSvc, org.UID, sample.UID, models.ResultStatusDown,
			now.Add(-time.Duration(minute+1)*time.Minute))
	}

	r.InDelta(100.0, availability(), 0.001, "a pending sample does not count")
	r.Positive(counting.checksAvailability.Load())

	paused, err := dbSvc.PauseUnavailableSample(ctx, sample.UID, now)
	r.NoError(err)
	r.True(paused)
	r.InDelta(100.0, availability(), 0.001, "an unavailable sample does not count")

	// Control: the same failures on an ordinary check lower the figure.
	ordinary := createSample(t, dbSvc, org.UID, orgSlug+"-ordinary", nil)
	for minute := range 3 {
		seedRawResult(ctx, t, dbSvc, org.UID, ordinary.UID, models.ResultStatusDown,
			now.Add(-time.Duration(minute+1)*time.Minute))
	}

	r.InDelta(75.0, availability(), 0.001)

	// 9 up + 3 down: the sample's failures would make it 60 %.
	r.NoError(dbSvc.DeleteCheck(ctx, sample.UID))
	r.InDelta(75.0, availability(), 0.001, "a deleted sample still does not count")

	// A kept sample counts in full, its earlier failures included.
	kept := createSample(t, dbSvc, org.UID, orgSlug+"-kept", &pending)
	for minute := range 3 {
		seedRawResult(ctx, t, dbSvc, org.UID, kept.UID, models.ResultStatusDown,
			now.Add(-time.Duration(minute+1)*time.Minute))
	}

	r.InDelta(75.0, availability(), 0.001)

	no := false
	_, err = svc.UpdateCheck(ctx, org.Slug, kept.UID, &checks.UpdateCheckRequest{Sample: &no})
	r.NoError(err)
	r.InDelta(60.0, availability(), 0.001)
}

func TestSampleAvailability_SQLite(t *testing.T) {
	t.Parallel()

	_, dbSvc, _ := newStatsService(t, "samples-avail-host")
	runSampleAvailabilityScenario(t, dbSvc, "samples-avail")
}

var errInjectedSampleAvailability = errors.New("injected sample availability failure")

// A failed read of the samples fails the availability, never a figure that
// silently counts them.
func TestSampleAvailabilityReadFailures(t *testing.T) {
	t.Parallel()

	for name, fault := range map[string]*countingAvailabilityDB{
		"list":         {listErr: errInjectedSampleAvailability},
		"availability": {availabilityErr: errInjectedSampleAvailability},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx := t.Context()
			_, dbSvc, org := newStatsService(t, "samples-avail-fault")

			pending := models.SampleStatePending
			createSample(t, dbSvc, org.UID, "sample-fault", &pending)

			fault.Service = dbSvc
			entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
			svc := checks.NewService(fault, notifier.NewLocalEventNotifier(), disabledCreds(t), entSvc)

			_, err := svc.GetCheckStats(ctx, org.Slug)
			r.ErrorIs(err, errInjectedSampleAvailability)
		})
	}
}
