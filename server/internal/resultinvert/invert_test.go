package resultinvert

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func invertedCheck() *models.Check {
	return &models.Check{Inverted: true}
}

func resultOf(status models.ResultStatus, output models.JSONMap) *models.Result {
	s := int(status)
	return &models.Result{Status: &s, Output: output}
}

// statusPtr is a tiny helper for expected-status assertions.
func statusPtr(s models.ResultStatus) *int {
	v := int(s)
	return &v
}

// TestApplyInverted_MappingTable walks the full §1.1 status mapping.
func TestApplyInverted_MappingTable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  models.ResultStatus
		want *int // nil = unchanged
	}{
		{"up->down", models.ResultStatusUp, statusPtr(models.ResultStatusDown)},
		{"down->up", models.ResultStatusDown, statusPtr(models.ResultStatusUp)},
		{"timeout->up", models.ResultStatusTimeout, statusPtr(models.ResultStatusUp)},
		{"warning->down", models.ResultStatusWarning, statusPtr(models.ResultStatusDown)},
		{"error-unchanged", models.ResultStatusError, nil},
		{"created-unchanged", models.ResultStatusCreated, nil},
		{"running-unchanged", models.ResultStatusRunning, nil},
		{"degraded-unchanged", models.ResultStatusDegraded, nil},
		{"abandoned-unchanged", models.ResultStatusAbandoned, nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := resultOf(tc.raw, nil)
			ApplyInverted(invertedCheck(), result)

			if tc.want == nil {
				require.Equal(t, int(tc.raw), *result.Status)
				return
			}
			require.Equal(t, *tc.want, *result.Status)
		})
	}
}

// TestApplyInverted_NoOpCases: without an inverted check the result is left
// byte-identical — no output key is added, not even on a status that would
// otherwise flip.
func TestApplyInverted_NoOpCases(t *testing.T) {
	t.Parallel()

	result := resultOf(models.ResultStatusUp, models.JSONMap{"message": "all good"})

	ApplyInverted(nil, result) // nil check
	ApplyInverted(&models.Check{Inverted: false}, result)
	ApplyInverted(invertedCheck(), nil) // nil result
	nilStatus := &models.Result{Output: models.JSONMap{}}
	ApplyInverted(invertedCheck(), nilStatus)

	require.Equal(t, models.JSONMap{"message": "all good"}, result.Output)
	require.Equal(t, int(models.ResultStatusUp), *result.Status)
	require.Nil(t, nilStatus.Status)
}

// TestApplyInverted_UpToDown_RewritesFailure: on an up→down flip the original
// error/message move to original_error/original_message and BOTH error and
// message carry the expected-failure wording.
func TestApplyInverted_UpToDown_RewritesFailure(t *testing.T) {
	t.Parallel()

	result := resultOf(models.ResultStatusUp, models.JSONMap{
		"error":   "probe ok",
		"message": "all good",
		"kept":    "value",
	})
	ApplyInverted(invertedCheck(), result)

	require.Equal(t, int(models.ResultStatusDown), *result.Status)
	require.Equal(t, true, result.Output[OutputKeyInverted])
	require.Equal(t, "up", result.Output[OutputKeyOriginalStatus])
	require.Equal(t, "probe ok", result.Output[OutputKeyOriginalError])
	require.Equal(t, "all good", result.Output[OutputKeyOriginalMessage])
	require.Equal(t, ExpectedFailureWording, result.Output["error"])
	require.Equal(t, ExpectedFailureWording, result.Output["message"])
	require.Equal(t, "value", result.Output["kept"])
}

// TestApplyInverted_UpToDown_NilOutputIsSafe: an up with no output gets an
// output map created rather than a panic.
func TestApplyInverted_UpToDown_NilOutputIsSafe(t *testing.T) {
	t.Parallel()

	result := resultOf(models.ResultStatusUp, nil)
	ApplyInverted(invertedCheck(), result)

	require.NotNil(t, result.Output)
	require.Equal(t, true, result.Output[OutputKeyInverted])
	require.Equal(t, ExpectedFailureWording, result.Output["error"])
	require.NotContains(t, result.Output, OutputKeyOriginalError)
	require.NotContains(t, result.Output, OutputKeyOriginalMessage)
}

// TestApplyInverted_KeepOriginalDetail: down/timeout→up and warning→down keep
// the original error/message where they are — they explain why the condition
// was not met (or what the warning was).
func TestApplyInverted_KeepOriginalDetail(t *testing.T) {
	t.Parallel()

	cases := []models.ResultStatus{
		models.ResultStatusDown,
		models.ResultStatusTimeout,
		models.ResultStatusWarning,
	}
	for _, raw := range cases {
		result := resultOf(raw, models.JSONMap{
			"error":   "connection refused",
			"message": "timed out",
		})
		ApplyInverted(invertedCheck(), result)

		require.Equal(t, true, result.Output[OutputKeyInverted])
		word, ok := wireStatusWord(raw)
		require.True(t, ok)
		require.Equal(t, word, result.Output[OutputKeyOriginalStatus])
		require.Equal(t, "connection refused", result.Output["error"])
		require.Equal(t, "timed out", result.Output["message"])
		require.NotContains(t, result.Output, OutputKeyOriginalError)
		require.NotContains(t, result.Output, OutputKeyOriginalMessage)
	}
}

// TestApplyInverted_ErrorNothingStamped: an error row keeps its status and its
// output untouched — no provenance marker on a status that is not flipped.
func TestApplyInverted_ErrorNothingStamped(t *testing.T) {
	t.Parallel()

	result := resultOf(models.ResultStatusError, models.JSONMap{"error": "boom"})
	ApplyInverted(invertedCheck(), result)

	require.Equal(t, int(models.ResultStatusError), *result.Status)
	require.Equal(t, models.JSONMap{"error": "boom"}, result.Output)
}

// TestApplyInverted_LifecycleAndDegradedNothingStamped.
func TestApplyInverted_LifecycleAndDegradedNothingStamped(t *testing.T) {
	t.Parallel()

	for _, raw := range []models.ResultStatus{
		models.ResultStatusCreated, models.ResultStatusRunning,
		models.ResultStatusDegraded, models.ResultStatusAbandoned,
	} {
		result := resultOf(raw, nil)
		ApplyInverted(invertedCheck(), result)
		require.Nil(t, result.Output)
	}
}

// TestRawStatus_RoundTrip: a stamped row reads back its raw status through the
// output markers, whatever its stored (inverted) status.
func TestRawStatus_RoundTrip(t *testing.T) {
	t.Parallel()

	for _, raw := range []models.ResultStatus{
		models.ResultStatusUp, models.ResultStatusDown,
		models.ResultStatusTimeout, models.ResultStatusWarning,
	} {
		result := resultOf(raw, models.JSONMap{"message": "x"})
		ApplyInverted(invertedCheck(), result)

		require.Equal(t, raw, RawStatus(result))
	}
}

// TestRawStatus_UnstampedFallsBackToNumeric: a row written by a non-inverted
// path reads back its stored status.
func TestRawStatus_UnstampedFallsBackToNumeric(t *testing.T) {
	t.Parallel()

	require.Equal(t, models.ResultStatusUp, RawStatus(resultOf(models.ResultStatusUp, nil)))
	require.Equal(t, models.ResultStatusError, RawStatus(resultOf(models.ResultStatusError, models.JSONMap{
		OutputKeyInverted:       true, // stamped but no original_status word
		OutputKeyOriginalStatus: "WARNING",
	})))
	require.Equal(t, models.ResultStatusDown, RawStatus(resultOf(models.ResultStatusDown, models.JSONMap{
		OutputKeyInverted:       "yes", // not a bool true
		OutputKeyOriginalStatus: "up",
	})))
	require.Equal(t, models.ResultStatus(0), RawStatus(nil))
	require.Equal(t, models.ResultStatus(0), RawStatus(&models.Result{}))
}

// TestExpectedFailureWording is the wording every failure-reason reader must
// show; pinned so it cannot drift silently.
func TestExpectedFailureWording(t *testing.T) {
	t.Parallel()

	require.Equal(t, "Expected the check to fail, but it succeeded", ExpectedFailureWording)
}

// TestApplyInverted_ClonesOutputMap: the flip never mutates the caller's map.
// Callers pass models.JSONMap(req.Output), and request fields are read after
// the save (issue #1732 review).
func TestApplyInverted_ClonesOutputMap(t *testing.T) {
	t.Parallel()

	original := models.JSONMap{"message": "all good"}
	result := resultOf(models.ResultStatusUp, original)

	ApplyInverted(invertedCheck(), result)

	require.Equal(t, models.JSONMap{"message": "all good"}, original)
	require.Equal(t, true, result.Output[OutputKeyInverted])
	require.Equal(t, ExpectedFailureWording, result.Output["message"])
}
