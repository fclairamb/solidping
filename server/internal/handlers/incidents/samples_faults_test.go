package incidents_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

var errInjectedSampleFault = errors.New("injected sample fault")

// sampleFaultDB injects failures into the sample writes.
type sampleFaultDB struct {
	db.Service

	markErr  error
	pauseErr error
	noPause  bool
	eventErr error
}

func (f *sampleFaultDB) MarkSampleOK(ctx context.Context, checkUID string) (bool, error) {
	if f.markErr != nil {
		return false, f.markErr
	}

	return f.Service.MarkSampleOK(ctx, checkUID)
}

func (f *sampleFaultDB) PauseUnavailableSample(ctx context.Context, checkUID string, now time.Time) (bool, error) {
	if f.pauseErr != nil {
		return false, f.pauseErr
	}

	if f.noPause {
		return false, nil
	}

	return f.Service.PauseUnavailableSample(ctx, checkUID, now)
}

func (f *sampleFaultDB) CreateEvent(ctx context.Context, event *models.Event) error {
	if f.eventErr != nil && event.EventType == models.EventTypeCheckSampleUnavailable {
		return f.eventErr
	}

	return f.Service.CreateEvent(ctx, event)
}

func newSampleFaultSetup(t *testing.T, fault *sampleFaultDB) *holdSetup {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	fault.Service = dbSvc
	s := newHoldSetup(t, fault, "acme")
	jobs := jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil)
	s.svc = incidents.NewService(fault, jobs, s.clk, nil)

	return s
}

func TestSampleFirstSuccessWriteFailureKeepsPending(t *testing.T) {
	t.Parallel()

	s := newSampleFaultSetup(t, &sampleFaultDB{markErr: errInjectedSampleFault})
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	check = s.succeed(t, check)
	require.Equal(t, models.SampleStatePending, *check.SampleState, "retried at the next success")
	require.Equal(t, models.CheckStatusUp, check.Status)
}

func TestSamplePauseFailureIsReported(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	s := newSampleFaultSetup(t, &sampleFaultDB{pauseErr: errInjectedSampleFault})
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	check = s.fail(t, check)
	s.at(10 * time.Minute)

	res := models.NewResult(s.org.UID, check.UID, models.ResultStatusDown, 12)
	res.PeriodStart = s.clk.Now()
	r.NoError(s.dbSvc.CreateResult(ctx, res))
	r.ErrorIs(s.svc.ProcessCheckResult(ctx, check, res), errInjectedSampleFault)
	s.noActiveIncident(t, check)
}

// Another call paused the sample first: this one records nothing.
func TestSampleAlreadyPausedRecordsNothing(t *testing.T) {
	t.Parallel()

	s := newSampleFaultSetup(t, &sampleFaultDB{noPause: true})
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	check = s.fail(t, check)
	s.at(10 * time.Minute)
	check = s.fail(t, check)

	require.True(t, check.Enabled)
	require.Empty(t, s.sampleEvents(t, check))
	s.noActiveIncident(t, check)
}

// The pause stands even when its event cannot be written; a result without
// output pauses with an empty error.
func TestSamplePauseSurvivesEventFailure(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	s := newSampleFaultSetup(t, &sampleFaultDB{eventErr: errInjectedSampleFault})
	check := s.check(t, "sample-http", withSampleState(models.SampleStatePending))

	check = s.fail(t, check)
	s.at(10 * time.Minute)

	res := models.NewResult(s.org.UID, check.UID, models.ResultStatusDown, 12)
	res.PeriodStart = s.clk.Now()
	res.Output = nil
	r.NoError(s.dbSvc.CreateResult(ctx, res))
	r.NoError(s.svc.ProcessCheckResult(ctx, check, res))

	reloaded, err := s.dbSvc.GetCheck(ctx, s.org.UID, check.UID)
	r.NoError(err)
	r.False(reloaded.Enabled)
	r.Equal(models.SampleStateUnavailable, *reloaded.SampleState)
	r.Empty(s.sampleEvents(t, check), "the event write failed")
}
