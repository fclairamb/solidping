package app

import (
	"encoding/json"
	"net/http"

	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

// schedulingReviewResponse wraps the review in the standard { data: ... }
// envelope. Data is null until the first daily review has run.
type schedulingReviewResponse struct {
	Data *review.Result `json:"data"`
}

// getSchedulingReview serves GET /api/mgmt/scheduling-review: the result of the
// latest daily scheduling_review job (spec 2026-12-08-01), with each region's
// load profile score, the moves made, and its check-worker sizing verdict.
// Read-only and super-admin guarded, next to the cost-distribution endpoint.
func (s *Server) getSchedulingReview(writer http.ResponseWriter, req *http.Request) error {
	result := review.Latest(req.Context(), s.dbService.DB())

	data, err := json.Marshal(schedulingReviewResponse{Data: result})
	if err != nil {
		return err
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)

	_, err = writer.Write(data)

	return err
}
