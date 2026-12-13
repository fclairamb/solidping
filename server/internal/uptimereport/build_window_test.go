package uptimereport

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/i18n"
	"github.com/fclairamb/solidping/server/internal/slo"
)

// TestBuildWindowSharesTheScheduledReportCodePath: the evidence pack's report
// has the numbers of the scheduled one over the same window, but lists every
// check, has no trend and carries no link.
func TestBuildWindowSharesTheScheduledReportCodePath(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	env := newBuilderEnv(t)
	now := testNow()
	window := currentMonth(now)

	first := env.createCheck(t, "check-000")
	env.addRaw(t, first, now.Add(-time.Hour), 90, 100, 150)
	env.addIncident(t, first, now.Add(-3*time.Hour), 30*time.Minute, 10*time.Minute, 0)

	for i := 1; i < maxCheckRows+5; i++ {
		env.createCheck(t, fmt.Sprintf("check-%03d", i))
	}

	scheduled, err := env.builder.Build(env.ctx, env.org, monthlySchedule(env.org.UID), window, now)
	r.NoError(err)
	r.True(scheduled.Truncated)
	r.Len(scheduled.Checks, maxCheckRows)

	pack, err := env.builder.BuildWindow(env.ctx, env.org, window, "Europe/Paris", now)
	r.NoError(err)

	r.False(pack.Truncated)
	r.Len(pack.Checks, maxCheckRows+5, "every check is listed")
	r.Equal(scheduled.AvailabilityPct, pack.AvailabilityPct)
	r.Equal(scheduled.IncidentCount, pack.IncidentCount)
	r.Equal(scheduled.TotalDowntime, pack.TotalDowntime)
	r.Equal(scheduled.MedianTimeToAcknowledge, pack.MedianTimeToAcknowledge)

	r.True(pack.PrintMode)
	r.Equal("Europe/Paris", pack.Timezone)
	r.False(pack.HasPreviousData, "an audit window has no previous period")
	r.False(pack.ShowAvailabilityDelta)
	r.Empty(pack.DashboardURL)
	r.Empty(pack.OrgLogoURL)

	for _, row := range pack.Checks {
		r.Empty(row.URL)
	}
}

func TestBuildWindowFallsBackToUTCForABadTimezone(t *testing.T) {
	t.Parallel()

	env := newBuilderEnv(t)
	window := slo.Window{Start: testNow().Add(-48 * time.Hour), End: testNow()}

	for _, zone := range []string{"", "Mars/Base"} {
		data, err := env.builder.BuildWindow(env.ctx, env.org, window, zone, testNow())
		require.NoError(t, err)
		require.Equal(t, "UTC", data.Timezone)
	}
}

// TestPrintModeDropsTheEmailChrome renders the report with the pack's flag.
func TestPrintModeDropsTheEmailChrome(t *testing.T) {
	t.Parallel()

	env := newBuilderEnv(t)
	now := testNow()

	env.createCheck(t, "api")

	data, err := env.builder.BuildWindow(env.ctx, env.org, currentMonth(now), "UTC", now)
	require.NoError(t, err)

	written := data.In(i18n.English)
	written.UnsubscribeURL = ""

	formatter, err := email.NewFormatter()
	require.NoError(t, err)

	_, html, _, err := formatter.Format(TemplateName, i18n.English, written)
	require.NoError(t, err)
	require.NotContains(t, html, "solidping.io")
	require.NotContains(t, html, "http://")
	require.NotContains(t, html, "https://")
}
