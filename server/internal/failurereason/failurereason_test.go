package failurereason

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestOutputError(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Equal("boom", OutputError(models.JSONMap{"error": "boom"}))
	r.Equal("", OutputError(models.JSONMap{"error": 42}), "non-string rejected")
	r.Equal("", OutputError(models.JSONMap{"error": ""}), "empty string rejected")
	r.Equal("", OutputError(nil), "nil map is safe")
	r.Equal("", OutputError(models.JSONMap{"other": "x"}), "absent key")
}

func TestOutputMessage(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	r.Equal("hello", OutputMessage(models.JSONMap{"message": "hello"}))
	r.Equal("", OutputMessage(models.JSONMap{"message": 1}), "non-string rejected")
	r.Equal("", OutputMessage(models.JSONMap{"message": ""}), "empty string rejected")
	r.Equal("", OutputMessage(nil), "nil map is safe")
	r.Equal("", OutputMessage(models.JSONMap{"error": "x"}), "absent key")
}

func TestStatusCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		output models.JSONMap
		want   int
		wantOK bool
	}{
		{"int", models.JSONMap{"status_code": 503}, 503, true},
		{"int64", models.JSONMap{"status_code": int64(503)}, 503, true},
		{"float64 (jsonb roundtrip)", models.JSONMap{"status_code": float64(503)}, 503, true},
		{"float64 not a whole number", models.JSONMap{"status_code": float64(503.5)}, 0, false},
		{"json.Number", models.JSONMap{"status_code": json.Number("503")}, 503, true},
		{"json.Number not an int", models.JSONMap{"status_code": json.Number("5.3")}, 0, false},
		{"string rejected", models.JSONMap{"status_code": "503"}, 0, false},
		{"absent", models.JSONMap{}, 0, false},
		{"nil map", nil, 0, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got, ok := StatusCode(tc.output)
			require.Equal(t, tc.wantOK, ok)
			if tc.wantOK {
				require.Equal(t, tc.want, got)
			}
		})
	}
}

func TestStatusFallback(t *testing.T) {
	t.Parallel()

	statusOf := func(s models.ResultStatus) *int {
		v := int(s)
		return &v
	}

	tests := []struct {
		name   string
		status *int
		want   string
	}{
		{"nil", nil, ReasonDown},
		{"timeout", statusOf(models.ResultStatusTimeout), ReasonTimeout},
		{"error", statusOf(models.ResultStatusError), ReasonError},
		{"down", statusOf(models.ResultStatusDown), ReasonDown},
		{"up", statusOf(models.ResultStatusUp), ReasonDown},
		{"created", statusOf(models.ResultStatusCreated), ReasonDown},
		{"running", statusOf(models.ResultStatusRunning), ReasonDown},
		{"abandoned", statusOf(models.ResultStatusAbandoned), ReasonDown},
		{"degraded", statusOf(models.ResultStatusDegraded), ReasonDown},
		{"warning", statusOf(models.ResultStatusWarning), ReasonDown},
		{"out of range", statusOf(models.ResultStatus(99)), ReasonDown},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tc.want, StatusFallback(tc.status))
		})
	}
}

func TestStatusFallbackPinsCanonicalStrings(t *testing.T) {
	t.Parallel()

	// These exact strings are written into incident.details and read back by
	// the Slack formatters' getFailureReason — changing them breaks existing
	// incidents' rendering.
	require.Equal(t, "down", ReasonDown)
	require.Equal(t, "timeout", ReasonTimeout)
	require.Equal(t, "error", ReasonError)
}
