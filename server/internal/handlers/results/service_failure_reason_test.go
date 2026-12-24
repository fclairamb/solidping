package results

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/failurereason"
)

// failureReasonFixture is the shared SQLite in-memory setup for the
// failureReason tests: one org, one check, and a service over the DB.
type failureReasonFixture struct {
	db    *sqlite.Service
	org   *models.Organization
	check *models.Check
	svc   *Service
}

func newFailureReasonFixture(t *testing.T) *failureReasonFixture {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	r.NoError(dbSvc.Initialize(ctx))

	org := models.NewOrganization("failure-reason-org", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "failure-reason-check", "http")
	r.NoError(dbSvc.CreateCheck(ctx, check))

	return &failureReasonFixture{db: dbSvc, org: org, check: check, svc: NewService(dbSvc, nil)}
}

// seed persists one result row with the given status, output and period type.
func (f *failureReasonFixture) seed(
	t *testing.T, status models.ResultStatus, output models.JSONMap, periodType string,
) *models.Result {
	t.Helper()

	res := models.NewResult(f.org.UID, f.check.UID, status, 12.5)
	res.PeriodStart = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	res.Output = output
	if periodType != "" {
		res.PeriodType = periodType
	}

	require.NoError(t, f.db.CreateResult(t.Context(), res))

	return res
}

// row fetches the single seeded row back through the API with `with`,
// narrowed by a status filter so the check's "created" lifecycle marker row
// does not come back alongside the seeded row.
func (f *failureReasonFixture) row(t *testing.T, with []string, status string) *ResultResponse {
	t.Helper()

	resp, err := f.svc.ListResults(t.Context(), f.org.Slug, &ListResultsOptions{
		Checks:   []string{f.check.UID},
		Size:     100,
		With:     with,
		Statuses: []string{status},
	})
	require.NoError(t, err)
	require.Len(t, resp.Data, 1)

	return &resp.Data[0]
}

func TestListResults_FailureReasonErrorCollapsed(t *testing.T) {
	t.Parallel()

	f := newFailureReasonFixture(t)
	f.seed(t, models.ResultStatusDown,
		models.JSONMap{"error": "\n  connection\trefused\n\tto 10.0.0.1  "}, "")

	row := f.row(t, []string{"failureReason"}, "down")
	require.NotNil(t, row.FailureReason)
	require.Equal(t, "connection refused to 10.0.0.1", *row.FailureReason,
		"newlines, tabs and indentation collapse to one space and the value trims")
}

func TestListResults_FailureReasonMessageBranch(t *testing.T) {
	t.Parallel()

	f := newFailureReasonFixture(t)
	// Passive shape: no error key, only a message.
	f.seed(t, models.ResultStatusDown,
		models.JSONMap{"message": "signal never arrived"}, "")

	row := f.row(t, []string{"failureReason"}, "down")
	require.NotNil(t, row.FailureReason)
	require.Equal(t, "signal never arrived", *row.FailureReason)
}

func TestListResults_FailureReasonStatusCode(t *testing.T) {
	t.Parallel()

	f := newFailureReasonFixture(t)
	f.seed(t, models.ResultStatusDown,
		models.JSONMap{"status_code": 503}, "")

	row := f.row(t, []string{"failureReason"}, "down")
	require.NotNil(t, row.FailureReason)
	require.Equal(t, "HTTP 503", *row.FailureReason)
}

func TestListResults_FailureReasonStatusFallbacks(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status models.ResultStatus
		want   string
	}{
		{"timeout", models.ResultStatusTimeout, "Timed out"},
		{"error", models.ResultStatusError, "Error"},
		{"down", models.ResultStatusDown, "Down"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFailureReasonFixture(t)
			f.seed(t, tc.status, models.JSONMap{}, "")

			row := f.row(t, []string{"failureReason"}, "down")
			require.NotNil(t, row.FailureReason)
			require.Equal(t, tc.want, *row.FailureReason)
		})
	}
}

func TestListResults_FailureReasonRuneCap(t *testing.T) {
	t.Parallel()

	f := newFailureReasonFixture(t)

	// 400 identical multi-byte runes (é, 3 bytes each) — the cap must land on
	// a rune boundary, not inside a rune.
	long := strings.Repeat("é", 400)
	f.seed(t, models.ResultStatusDown, models.JSONMap{"error": long}, "")

	row := f.row(t, []string{"failureReason"}, "down")
	require.NotNil(t, row.FailureReason)

	got := *row.FailureReason
	require.True(t, utf8.ValidString(got), "capped reason must stay valid UTF-8")
	require.Len(t, []rune(got), failurereason.MaxReasonRunes+1, "300 runes plus the ellipsis")
	require.True(t, strings.HasSuffix(got, "…"), "capped reason ends with an ellipsis")
	require.Equal(t, strings.Repeat("é", failurereason.MaxReasonRunes)+"…", got)
}

func TestListResults_FailureReasonGating(t *testing.T) {
	t.Parallel()

	t.Run("up row carrying status_code 200 is omitted", func(t *testing.T) {
		t.Parallel()

		f := newFailureReasonFixture(t)

		f.seed(t, models.ResultStatusUp, models.JSONMap{"status_code": 200}, "")
		row := f.row(t, []string{"failureReason"}, "up")
		require.Nil(t, row.FailureReason,
			"an up row is not a failure even when it carries a status_code")
	})

	t.Run("hour rollup row is omitted", func(t *testing.T) {
		t.Parallel()

		f := newFailureReasonFixture(t)

		res := f.seed(t, models.ResultStatusDown,
			models.JSONMap{"error": "rollup rows have no output"}, models.PeriodTypeHour)
		total, successful := 60, 10
		res.TotalChecks = &total
		res.SuccessfulChecks = &successful

		row := f.row(t, []string{"failureReason"}, "down")
		require.Nil(t, row.FailureReason, "rollup rows have no output to derive from")
	})

	t.Run("without failureReason in with is omitted", func(t *testing.T) {
		t.Parallel()

		f := newFailureReasonFixture(t)

		f.seed(t, models.ResultStatusDown, models.JSONMap{"error": "boom"}, "")
		row := f.row(t, []string{"durationMs", "region"}, "down")
		require.Nil(t, row.FailureReason)
	})
}

func TestListResults_FailureReasonDoesNotLeakOutput(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	f := newFailureReasonFixture(t)
	f.seed(t, models.ResultStatusDown,
		models.JSONMap{"error": "boom", "body": "secret response body"}, "")

	with := []string{"failureReason"}
	row := f.row(t, with, "down")

	// Derived field present…
	r.NotNil(row.FailureReason)
	r.Equal("boom", *row.FailureReason)

	// …but the blob itself is not serialized onto the response.
	r.Nil(row.Output, "with=failureReason alone must not leak the output blob")
}

func TestListResults_FailureReasonNeedsBlobs(t *testing.T) {
	t.Parallel()

	require.True(t, needsBlobs([]string{"failureReason"}),
		"requesting failureReason must force the blob projection so the output is readable")
	require.True(t, needsBlobs([]string{"FailureReason"}),
		"with values are matched case-insensitively")
	require.False(t, needsBlobs(nil))
}

func TestFailureReasonFor_Unit(t *testing.T) {
	t.Parallel()
	t.Run("nil status", func(t *testing.T) {
		t.Parallel()

		res := models.NewResult("o", "c", models.ResultStatusDown, 1)
		res.Status = nil
		_, ok := failurereason.ForResult(res)
		require.False(t, ok)
	})

	t.Run("non-raw period type", func(t *testing.T) {
		t.Parallel()

		res := models.NewResult("o", "c", models.ResultStatusDown, 1)
		res.PeriodType = models.PeriodTypeHour
		_, ok := failurereason.ForResult(res)
		require.False(t, ok)
	})
}
