package incidents_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// First-boot samples (spec 2026-12-16-21). Every "no incident" case has its
// control in this file: the same sequence on an ordinary or ok check opens one.

func newSampleSetup(t *testing.T) *holdSetup {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return newHoldSetup(t, dbSvc, "acme")
}

func withSampleState(state string) func(*models.Check) {
	return func(c *models.Check) {
		c.Status = models.CheckStatusCreated
		c.SampleState = &state
	}
}

func (s *holdSetup) sampleEvents(t *testing.T, check *models.Check) []*models.Event {
	t.Helper()

	uid := check.UID
	events, err := s.dbSvc.ListEvents(t.Context(), &models.ListEventsFilter{
		OrganizationUID: s.org.UID,
		CheckUID:        &uid,
		EventTypes:      []models.EventType{models.EventTypeCheckSampleUnavailable},
	})
	require.NoError(t, err)

	return events
}

func (s *holdSetup) noQueuedJob(t *testing.T) {
	t.Helper()

	jobs, err := s.dbSvc.ListJobs(t.Context(), &s.org.UID, 100)
	require.NoError(t, err)
	require.Empty(t, jobs, "no notification may be queued")
}

func TestPendingSampleStaysValidatingDuringGracePeriod(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	r := require.New(t)
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	for minute := range 10 {
		s.at(time.Duration(minute) * time.Minute)
		check = s.fail(t, check)
		r.Equal(models.CheckStatusValidating, check.Status, "minute %d", minute)
	}

	s.noActiveIncident(t, check)
	s.noQueuedJob(t)
	r.True(check.Enabled)
	r.Equal(models.SampleStatePending, *check.SampleState)
	r.Empty(s.sampleEvents(t, check))
}

func TestPendingSampleIsPausedAfterGracePeriod(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	r := require.New(t)
	ctx := t.Context()
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))
	r.NoError(s.dbSvc.CreateCheckJob(ctx, models.NewCheckJob(s.org.UID, check.UID, check.Period)))

	check = s.fail(t, check)
	s.at(5 * time.Minute)
	check = s.fail(t, check)
	s.at(10 * time.Minute)
	check = s.fail(t, check)

	r.False(check.Enabled)
	r.Equal(models.SampleStateUnavailable, *check.SampleState)
	r.Nil(check.FirstFailureAt)
	r.Nil(check.FirstSuccessSinceFailureAt)
	r.Equal(models.CheckStatusValidating, check.Status)

	jobs, err := s.dbSvc.ListCheckJobsByCheckUID(ctx, check.UID)
	r.NoError(err)
	r.Empty(jobs)

	events := s.sampleEvents(t, check)
	r.Len(events, 1)
	r.Equal("connection refused", events[0].Payload["error"])
	r.Equal("sample-http", events[0].Payload["check_slug"])
	r.Equal("tcp", events[0].Payload["check_type"])
	r.Equal(s.base.Format(time.RFC3339), events[0].Payload["first_failure_at"])

	s.noActiveIncident(t, check)
	s.noQueuedJob(t)

	// A late result of another region changes nothing on the paused sample.
	s.at(11 * time.Minute)
	check = s.fail(t, check)
	r.False(check.Enabled)
	r.Equal(models.CheckStatusValidating, check.Status)
	s.noActiveIncident(t, check)
	r.Len(s.sampleEvents(t, check), 1)
}

func TestPendingSampleBecomesOKOnFirstSuccess(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	r := require.New(t)
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	check = s.fail(t, check)
	s.at(time.Minute)
	check = s.succeed(t, check)

	r.Equal(models.SampleStateOK, *check.SampleState)
	r.Equal(models.CheckStatusUp, check.Status)
	r.True(check.Enabled)

	// From then on it confirms like any check (control).
	s.at(2 * time.Minute)
	check = s.fail(t, check)
	s.at(4*time.Minute + time.Second)
	check = s.fail(t, check)
	s.activeIncident(t, check)
	r.Equal(models.CheckStatusDown, check.Status)
}

func TestOKSampleOpensIncidentAfterConfirmation(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	check := s.check(t, "sample-ok", withSampleState(models.SampleStateOK))

	check = s.fail(t, check)
	s.noActiveIncident(t, check)
	s.at(2 * time.Minute)
	check = s.fail(t, check)
	s.activeIncident(t, check)
}

func TestOrdinaryCheckOpensIncidentAfterConfirmation(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	check := s.check(t, "ordinary", nil)

	check = s.fail(t, check)
	s.noActiveIncident(t, check)
	s.at(2 * time.Minute)
	check = s.fail(t, check)
	s.activeIncident(t, check)
	require.Equal(t, models.CheckStatusDown, check.Status)
}

func TestWarningConfirmsPendingSample(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	r := require.New(t)
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	check = s.result(t, check, models.ResultStatusWarning)
	r.Equal(models.SampleStateOK, *check.SampleState)
	r.Equal(models.CheckStatusWarning, check.Status)
}

// The in-memory check is a claim-time snapshot that still says pending; the
// user kept the sample meanwhile (NULL on the live row): the incident opens.
func TestKeptSampleSnapshotStillOpensIncident(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	r := require.New(t)
	ctx := t.Context()
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	r.NoError(s.dbSvc.UpdateCheck(ctx, check.UID, &models.CheckUpdate{ClearSampleState: true}))

	snapshot := *check
	pending := models.SampleStatePending
	snapshot.SampleState = &pending

	s.fail(t, &snapshot)
	s.at(2 * time.Minute)
	snapshot.SampleState = &pending
	s.fail(t, &snapshot)

	s.activeIncident(t, check)
}

// A pending sample whose first real result lands inside a maintenance window
// still learns that it works.
func TestPendingSampleSucceedingInMaintenanceBecomesOK(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	r := require.New(t)
	ctx := t.Context()
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	window := models.NewMaintenanceWindow(s.org.UID, "deploy", s.base.Add(-time.Minute), s.base.Add(time.Hour))
	r.NoError(s.dbSvc.CreateMaintenanceWindow(ctx, window))
	r.NoError(s.dbSvc.SetMaintenanceWindowChecks(ctx, window.UID, []string{check.UID}, nil))

	check = s.succeed(t, check)
	r.Equal(models.SampleStateOK, *check.SampleState)
}

func TestPausedSampleErrorIsCut(t *testing.T) {
	t.Parallel()

	s := newSampleSetup(t)
	r := require.New(t)
	ctx := t.Context()
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	check = s.fail(t, check)
	s.at(10 * time.Minute)

	res := models.NewResult(s.org.UID, check.UID, models.ResultStatusDown, 12)
	res.PeriodStart = s.clk.Now()
	res.Output["error"] = strings.Repeat("é", 600)
	r.NoError(s.dbSvc.CreateResult(ctx, res))
	r.NoError(s.svc.ProcessCheckResult(ctx, check, res))

	events := s.sampleEvents(t, check)
	r.Len(events, 1)
	text, _ := events[0].Payload["error"].(string)
	r.Equal(models.SampleErrorMaxLen, len([]rune(text)))
}
