package failurereason_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/failurereason"
)

func TestForResult(t *testing.T) {
	t.Parallel()

	raw := func(status models.ResultStatus, output models.JSONMap) *models.Result {
		result := models.NewResult("org", "check", status, 1)
		result.Output = output

		return result
	}

	cases := []struct {
		name   string
		result *models.Result
		want   string
		ok     bool
	}{
		{"error first", raw(models.ResultStatusDown, models.JSONMap{"error": "a\n  b", "message": "m"}), "a b", true},
		{"message", raw(models.ResultStatusDown, models.JSONMap{"message": "m"}), "m", true},
		{"status code", raw(models.ResultStatusDown, models.JSONMap{checkerdef.OutputKeyStatusCode: 503}), "HTTP 503", true},
		{"down", raw(models.ResultStatusDown, nil), "Down", true},
		{"timeout", raw(models.ResultStatusTimeout, nil), "Timed out", true},
		{"error", raw(models.ResultStatusError, nil), "Error", true},
		{"up", raw(models.ResultStatusUp, nil), "", false},
		{"unknown status", raw(models.ResultStatus(99), nil), "", false},
		{"rollup", &models.Result{PeriodType: models.PeriodTypeHour}, "", false},
		{"long", raw(models.ResultStatusDown, models.JSONMap{
			"error": strings.Repeat("é", failurereason.MaxReasonRunes+10),
		}), strings.Repeat("é", failurereason.MaxReasonRunes) + "…", true},
	}

	for _, tcase := range cases {
		got, ok := failurereason.ForResult(tcase.result)
		require.Equal(t, tcase.ok, ok, tcase.name)
		require.Equal(t, tcase.want, got, tcase.name)
	}
}
