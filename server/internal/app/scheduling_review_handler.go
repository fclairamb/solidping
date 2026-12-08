package app

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/fclairamb/solidping/server/internal/scheduling/review"
)

// schedulingReviewResponse wraps the report in the standard { data: ... }
// envelope.
type schedulingReviewResponse struct {
	Data *review.Report `json:"data"`
}

// getSchedulingReview serves GET /api/mgmt/scheduling/review (spec
// 2026-12-08-01): the daily scheduling review run now as a dry run. It shows
// how crowded each region is, the moves the next review would make, and the
// sizing verdict of each region. Nothing is written.
//
// Read-only and super-admin guarded (registered on the mgmtAdmin group), next
// to the cost-distribution endpoint it builds on.
func (s *Server) getSchedulingReview(writer http.ResponseWriter, req *http.Request) error {
	opts := review.Options{}

	if s.config != nil {
		sched := s.config.Server.Scheduling
		opts.PeakRatio = sched.ReviewPeakRatio
		opts.MaxMovesPercent = sched.ReviewMaxMovesPercent
	}

	report, err := review.Run(req.Context(), s.dbService.DB(), time.Now(), opts)
	if err != nil {
		return err
	}

	data, err := json.Marshal(schedulingReviewResponse{Data: report})
	if err != nil {
		return err
	}

	writer.Header().Set("Content-Type", "application/json")
	writer.WriteHeader(http.StatusOK)

	_, err = writer.Write(data)

	return err
}
