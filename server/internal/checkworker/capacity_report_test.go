package checkworker

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkworker/scheduling"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/utils/timeutils"
)

// TestReportCapacity: the worker reports its pool and fast-lane reservation at
// registration (spec 2026-12-08-01); the host hint depends on whether the host
// memory is known, so only its consistency is asserted.
func TestReportCapacity(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	worker := &CheckWorker{poolSize: 40, fastLaneReserved: 5}

	plain := &models.Worker{}
	worker.reportCapacity(plain)
	r.Equal(40, *plain.PoolSize)
	r.Equal(5, *plain.FastLaneReserved)

	browser := &models.Worker{Capabilities: []string{models.CapabilityBrowser}}
	worker.reportCapacity(browser)

	if plain.MaxPoolHint != nil {
		r.NotNil(browser.MaxPoolHint)
		r.GreaterOrEqual(*plain.MaxPoolHint, *browser.MaxPoolHint, "browser runners are heavier")
	} else {
		r.Nil(browser.MaxPoolHint)
	}
}

// TestCalculateNextScheduledAtHonoursPhaseOffset: the worker's release path
// follows the stored phase_offset, the same one reconcile writes (spec
// 2026-12-08-01), and falls back to the hash phase without one.
func TestCalculateNextScheduledAtHonoursPhaseOffset(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	worker := &CheckWorker{}
	now := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	check := &models.Check{UID: "chk", Period: timeutils.Duration(time.Minute)}
	job := &models.CheckJob{CheckUID: "chk", Period: timeutils.Duration(time.Minute), Check: check}

	hash := worker.calculateNextScheduledAtFrom(job, now)
	r.Equal(scheduling.NextAligned(now, time.Minute, time.Minute, "chk", nil, nil, 0), hash)

	off := 37
	check.PhaseOffset = &off
	r.Equal(37, worker.calculateNextScheduledAtFrom(job, now).Second())
}
