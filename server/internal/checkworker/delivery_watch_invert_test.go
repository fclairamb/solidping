package checkworker

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestDeliveryWatchInvertsMissedProbeToUp: for an inverted email check, a
// probe that never arrives is the healthy case — the watch's raw `down`
// (missed probe) is stored as `up` (issue #1732).
func TestDeliveryWatchInvertsMissedProbeToUp(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	f := newWatchFixture(t, models.JSONMap{"max_delivery_delay": "10m"})
	r.NoError(f.svc.UpdateCheck(t.Context(), f.email.UID, &models.CheckUpdate{Inverted: boolPtr(true)}))

	sentAt := f.now.Add(-11 * time.Minute).Truncate(time.Second)
	f.recordSend(t, sentAt)

	wrote, err := f.watch.Sweep(t.Context(), f.worker, f.now)
	r.NoError(err)
	r.Equal(1, wrote)

	rows := f.emailRows(t)
	r.Len(rows, 1)
	r.Equal(int(checkerdef.StatusUp), *rows[0].Status)
	r.Equal(true, rows[0].Output["inverted"])
	r.Equal("down", rows[0].Output["original_status"])
	// The watch's own wording stays: it explains why the probe is deemed late.
	r.Equal("sent at "+sentAt.UTC().Format("15:04")+", not received after 10m", rows[0].Output["message"])
}
