package heartbeat_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestInvertedHeartbeatFlipsBeat: a beat on time is the wrong state for an
// inverted heartbeat, so the stored row is `down` with the expected-failure
// wording, and the raw verdict is recoverable from the output markers.
func TestInvertedHeartbeatFlipsBeat(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	s := newHeartbeatSetup(t)
	r.NoError(s.dbSvc.UpdateCheck(t.Context(), s.check.UID, &models.CheckUpdate{Inverted: ptrBool(true)}))

	r.NoError(s.svc.ReceiveHeartbeat(
		t.Context(), s.org.Slug, s.check.UID, testToken, "up", "", 0,
		"my-cron/1.0", "203.0.113.7", "POST", nil,
	))

	result := s.lastResult(t)
	r.Equal(int(models.ResultStatusDown), *result.Status)
	r.Equal(true, result.Output["inverted"])
	r.Equal("up", result.Output["original_status"])
	r.Equal("Expected the check to fail, but it succeeded", result.Output["error"])
	r.Equal("Expected the check to fail, but it succeeded", result.Output["message"])
}

// TestInvertedHeartbeatFailureBeatBecomesUp: a deliberate `?status=down` beat
// means the condition was NOT met — the healthy case for an inverted check.
func TestInvertedHeartbeatFailureBeatBecomesUp(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	s := newHeartbeatSetup(t)
	r.NoError(s.dbSvc.UpdateCheck(t.Context(), s.check.UID, &models.CheckUpdate{Inverted: ptrBool(true)}))

	r.NoError(s.svc.ReceiveHeartbeat(
		t.Context(), s.org.Slug, s.check.UID, testToken, "down", "", 0,
		"my-cron/1.0", "203.0.113.7", "POST", nil,
	))

	result := s.lastResult(t)
	r.Equal(int(models.ResultStatusUp), *result.Status)
	r.Equal("down", result.Output["original_status"])
	// The original detail stays: it explains why the condition was not met.
	r.NotContains(result.Output, "original_message")
}

// TestNonInvertedHeartbeatUnchanged: positive control — no marker, no flip.
func TestNonInvertedHeartbeatUnchanged(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	s := newHeartbeatSetup(t)

	r.NoError(s.svc.ReceiveHeartbeat(
		t.Context(), s.org.Slug, s.check.UID, testToken, "up", "", 0, "", "", "", nil,
	))

	result := s.lastResult(t)
	r.Equal(int(models.ResultStatusUp), *result.Status)
	r.NotContains(result.Output, "inverted")
	r.NotContains(result.Output, "original_status")
}

func ptrBool(v bool) *bool { return &v }
