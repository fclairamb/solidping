package review

import (
	"context"
	"encoding/json"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// JobType is the job type of the daily review (jobdef.JobTypeSchedulingReview).
const JobType = "scheduling_review"

// NoRegion is the region label of region-less jobs in a Result.
const NoRegion = "any"

// Latest returns the result stored on the most recent
// successful scheduling_review job, or nil when there is none (yet).
func Latest(ctx context.Context, db *bun.DB) *Result {
	var job models.Job

	err := db.NewSelect().Model(&job).
		Where("type = ?", JobType).
		Where("status = ?", models.JobStatusSuccess).
		Order("updated_at DESC").
		Limit(1).
		Scan(ctx)
	if err != nil || len(job.Output) == 0 {
		return nil
	}

	raw, err := json.Marshal(job.Output)
	if err != nil {
		return nil
	}

	var result Result
	if err := json.Unmarshal(raw, &result); err != nil || result.RanAt.IsZero() {
		return nil
	}

	return &result
}

// QuietFor returns the quiet seconds the review stored for a region (NoRegion
// for a region-less check), nil when there are none.
func (r *Result) QuietFor(region string) []int {
	if r == nil {
		return nil
	}

	for i := range r.Regions {
		if r.Regions[i].Region == region {
			return r.Regions[i].QuietSeconds
		}
	}

	return nil
}
