package jobtypes

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

func TestCommonOutput(t *testing.T) {
	t.Parallel()

	raw := func(status models.ResultStatus, output models.JSONMap) *models.Result {
		res := models.NewResult(testOrgUID, testCheckUID, status, 1)
		res.Output = output

		return res
	}
	rollup := func(total int, output models.JSONMap) *models.Result {
		res := raw(models.ResultStatusUp, output)
		res.PeriodType = models.PeriodTypeHour
		res.TotalChecks = &total

		return res
	}
	up, down, abandoned := models.ResultStatusUp, models.ResultStatusDown, models.ResultStatusAbandoned

	tests := []struct {
		name    string
		sources []*models.Result
		want    models.JSONMap
	}{
		{
			"a single result keeps its output unchanged",
			[]*models.Result{raw(down, models.JSONMap{"error": "refused", "hops": []any{"a", "b"}, "code": nil})},
			models.JSONMap{"error": "refused", "hops": []any{"a", "b"}, "code": nil},
		},
		{
			"identical keys are kept, the others dropped",
			[]*models.Result{
				raw(up, models.JSONMap{"url": "https://acme.example", "message": "a", "only": 1.0}),
				raw(down, models.JSONMap{"url": "https://acme.example", "message": "b"}),
			},
			models.JSONMap{"url": "https://acme.example"},
		},
		{
			"nested values are kept whole or not at all",
			[]*models.Result{
				raw(up, models.JSONMap{"same": map[string]any{"a": 1.0}, "diff": map[string]any{"a": 1.0, "b": 1.0}}),
				raw(up, models.JSONMap{"same": map[string]any{"a": 1.0}, "diff": map[string]any{"a": 1.0, "b": 2.0}}),
			},
			models.JSONMap{"same": map[string]any{"a": 1.0}},
		},
		{
			"an explicit null is not a missing key",
			[]*models.Result{
				raw(up, models.JSONMap{"code": nil, "message": "ok"}), raw(up, models.JSONMap{"message": "ok"}),
			},
			models.JSONMap{"message": "ok"},
		},
		{
			"nothing in common",
			[]*models.Result{raw(up, models.JSONMap{"message": "a"}), raw(up, models.JSONMap{"message": "b"})},
			nil,
		},
		{
			"rows that are not probes are ignored",
			[]*models.Result{
				raw(models.ResultStatusCreated, models.JSONMap{"message": "Check created"}),
				raw(abandoned, models.JSONMap{"message": "abandoned"}),
				raw(down, models.JSONMap{"message": "refused"}),
			},
			models.JSONMap{"message": "refused"},
		},
		{
			"a rollup that lost its output, first",
			[]*models.Result{rollup(60, nil), rollup(60, models.JSONMap{"message": "ok"})},
			nil,
		},
		{
			"a rollup that lost its output, last",
			[]*models.Result{
				rollup(60, models.JSONMap{"message": "ok"}), rollup(60, models.JSONMap{"message": "ok"}), rollup(60, nil),
			},
			nil,
		},
		{
			"a rollup without any probe is ignored",
			[]*models.Result{rollup(0, nil), rollup(60, models.JSONMap{"message": "ok"})},
			models.JSONMap{"message": "ok"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, commonOutput(tt.sources))
		})
	}
}

// TestAggregatePeriod_KeepsCommonOutput runs the real job steps, raw to hour to
// day to month, and reads each rollup back from the database.
func TestAggregatePeriod_KeepsCommonOutput(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	fx := newArchiveFixture(t)
	run := &AggregationJobRun{archiverSet: true}

	now := time.Now().UTC()
	day := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(-2, 0, 0)

	addRaw := func(at time.Time, output models.JSONMap) {
		res := models.NewResult(fx.org.UID, fx.check.UID, models.ResultStatusDown, 1)
		res.PeriodStart = at
		res.Output = output
		r.NoError(fx.db.CreateResult(t.Context(), res))
	}
	compact := func(source, target string) {
		for {
			aggregated, _, err := run.aggregatePeriod(t.Context(), fx.jctx, fx.org.UID, source, target)
			r.NoError(err)

			if !aggregated {
				return
			}
		}
	}
	outputs := func(period string) map[time.Time]models.JSONMap {
		byStart := map[time.Time]models.JSONMap{}
		for _, row := range fx.rollups(t, period) {
			byStart[row.PeriodStart.UTC()] = row.Output
		}

		return byStart
	}

	single := models.JSONMap{"error": "connection refused", "statusCode": 503.0, "attempt": "first"}
	addRaw(day.Add(5*time.Minute), single)
	addRaw(day.Add(time.Hour), models.JSONMap{"error": "connection refused", "statusCode": 503.0, "attempt": "second"})
	addRaw(day.Add(90*time.Minute), models.JSONMap{"error": "connection refused", "statusCode": 502.0, "attempt": "third"})

	compact(models.PeriodTypeRaw, models.PeriodTypeHour)
	r.Equal(map[time.Time]models.JSONMap{
		day:                single,
		day.Add(time.Hour): {"error": "connection refused"},
	}, outputs(models.PeriodTypeHour))

	compact(models.PeriodTypeHour, models.PeriodTypeDay)
	r.Equal(map[time.Time]models.JSONMap{day: {"error": "connection refused"}}, outputs(models.PeriodTypeDay))

	compact(models.PeriodTypeDay, models.PeriodTypeMonth)
	r.Equal(map[time.Time]models.JSONMap{day: {"error": "connection refused"}}, outputs(models.PeriodTypeMonth))
}
