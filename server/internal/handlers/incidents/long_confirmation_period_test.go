package incidents_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// A 7-day confirmation period (allowed since the cap moved to 30 days) keeps a
// check from opening an incident until it has been failing for the whole week,
// and any success in between resets the clock.
const weekConfirmation = 7 * 24 * 3600

func newLongConfirmationSetup(t *testing.T) (*holdSetup, *models.Check) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	s := newHoldSetup(t, dbSvc, "acme")
	check := s.check(t, "noisy", func(c *models.Check) {
		c.ConfirmationPeriodSeconds = weekConfirmation
	})

	return s, check
}

func TestLongConfirmationPeriodOpensIncidentAfterSevenDays(t *testing.T) {
	t.Parallel()

	s, check := newLongConfirmationSetup(t)
	day := 24 * time.Hour

	check = s.fail(t, check)
	for _, d := range []int{1, 3, 6} {
		s.at(time.Duration(d) * day)
		check = s.fail(t, check)
		s.noActiveIncident(t, check)
	}

	s.at(7*day + time.Minute)
	check = s.fail(t, check)
	s.activeIncident(t, check)
}

func TestLongConfirmationPeriodResetsOnSuccess(t *testing.T) {
	t.Parallel()

	s, check := newLongConfirmationSetup(t)
	day := 24 * time.Hour

	check = s.fail(t, check)
	s.at(6 * day)
	check = s.fail(t, check)
	s.noActiveIncident(t, check)

	// One success wipes the clock: 8 days after the first failure there is
	// still no incident because the streak restarted at day 6.
	s.at(6*day + time.Hour)
	check = s.succeed(t, check)
	s.at(6*day + 2*time.Hour)
	check = s.fail(t, check)
	s.at(8 * day)
	check = s.fail(t, check)
	s.noActiveIncident(t, check)

	s.at(6*day + 2*time.Hour + 7*day + time.Minute)
	check = s.fail(t, check)
	s.activeIncident(t, check)
}
