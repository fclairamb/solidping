package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// TestGetSchedulingReview_Handler checks that the endpoint answers a dry run:
// the report says so, and no check gets a pinned phase.
func TestGetSchedulingReview_Handler(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("srhorg", "SRH Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	for _, slug := range []string{"rev-a", "rev-b", "rev-c"} {
		check := models.NewCheck(org.UID, slug, "http")
		check.Enabled = true
		check.Period = timeutils.Duration(time.Minute)
		r.NoError(dbSvc.CreateCheck(ctx, check))
	}

	cfg := &config.Config{}
	cfg.Server.Scheduling.ReviewApplySpread = true
	cfg.Server.Scheduling.ReviewPeakRatio = 1.5
	cfg.Server.Scheduling.ReviewMaxMovesPercent = 2

	srv := &Server{dbService: dbSvc, config: cfg}

	req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/mgmt/scheduling/review", http.NoBody)
	w := httptest.NewRecorder()

	r.NoError(srv.getSchedulingReview(w, req))
	r.Equal(http.StatusOK, w.Code)
	r.Equal("application/json", w.Header().Get("Content-Type"))

	var resp schedulingReviewResponse
	r.NoError(json.Unmarshal(w.Body.Bytes(), &resp))
	r.NotNil(resp.Data)
	r.True(resp.Data.DryRun, "the endpoint never writes, whatever the config says")
	r.Zero(resp.Data.Applied)

	pinned, err := dbSvc.DB().NewSelect().Model((*models.Check)(nil)).
		Where("phase_offset_seconds IS NOT NULL").Count(ctx)
	r.NoError(err)
	r.Zero(pinned)
}

// TestGetLastSchedulingReview_Handler checks that the endpoint answers null
// before any daily review, then the stored verdicts.
func TestGetLastSchedulingReview_Handler(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	srv := &Server{dbService: dbSvc, config: &config.Config{}}

	get := func() lastSchedulingReviewResponse {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/api/mgmt/scheduling/review/last", http.NoBody)
		w := httptest.NewRecorder()
		r.NoError(srv.getLastSchedulingReview(w, req))
		r.Equal(http.StatusOK, w.Code)
		r.Equal("application/json", w.Header().Get("Content-Type"))

		var resp lastSchedulingReviewResponse
		r.NoError(json.Unmarshal(w.Body.Bytes(), &resp))

		return resp
	}

	r.Nil(get().Data)

	report := &review.Report{At: time.Now().UTC(), Sizing: []review.RegionSizing{
		{Region: "eu", Verdict: review.VerdictRemove, AdviceCode: review.AdviceRemoveWorker},
	}}
	r.NoError(review.SaveLast(ctx, dbSvc, report))

	resp := get()
	r.NotNil(resp.Data)
	r.Len(resp.Data.Regions, 1)
	r.Equal(review.VerdictRemove, resp.Data.Regions[0].Verdict)
}
