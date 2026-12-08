package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

func TestGetSchedulingReview_Handler(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	srv := &Server{dbService: dbSvc}

	get := func() schedulingReviewResponse {
		w := httptest.NewRecorder()
		r.NoError(srv.getSchedulingReview(w, httptest.NewRequestWithContext(ctx, http.MethodGet,
			"/api/mgmt/scheduling-review", http.NoBody)))
		r.Equal(http.StatusOK, w.Code)
		r.Equal("application/json", w.Header().Get("Content-Type"))

		var resp schedulingReviewResponse
		r.NoError(json.Unmarshal(w.Body.Bytes(), &resp))

		return resp
	}

	// Before the first review the envelope is there, its data null.
	r.Nil(get().Data)

	raw, err := json.Marshal(review.Result{
		RanAt: time.Now(), ApplySpread: true,
		Regions: []review.RegionResult{{Region: "eu", Sizing: review.Sizing{Verdict: review.VerdictAdd}}},
	})
	r.NoError(err)

	var output models.JSONMap
	r.NoError(json.Unmarshal(raw, &output))

	job := models.NewJob(nil, review.JobType)
	job.Status = models.JobStatusSuccess
	job.Output = output
	r.NoError(dbSvc.CreateJob(ctx, job))

	got := get()
	r.NotNil(got.Data)
	r.Equal(review.VerdictAdd, got.Data.Regions[0].Sizing.Verdict)
}
