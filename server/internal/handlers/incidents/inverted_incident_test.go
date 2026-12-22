package incidents_test

// The inverted-check incident wording (issue #1732): an inverted check whose
// raw verdict is `up` reports `down`, and the incident that opens must carry
// the expected-failure sentence — the flip happens at save time, before the
// state machine sees the result.

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/jobs/jobsvc"
	"github.com/fclairamb/solidping/server/internal/notifier"
	"github.com/fclairamb/solidping/server/internal/resultinvert"
	"github.com/fclairamb/solidping/server/internal/utils/clock"
)

func TestInvertedUpResultOpensIncidentWithExpectedFailureWording(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	jobs := jobsvc.NewService(dbSvc.DB(), dbSvc, notifier.NewLocalEventNotifier(), nil)
	svc := incidents.NewService(dbSvc, jobs, clock.Real{}, nil)

	org := models.NewOrganization("inverted-incidents", "Inverted Incidents")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	check := models.NewCheck(org.UID, "nightly-absence", "http")
	check.Inverted = true
	check.Status = models.CheckStatusUp
	check.ConfirmationPeriodSeconds = 0
	check.RecoveryPeriodSeconds = 0
	r.NoError(dbSvc.CreateCheck(ctx, check))

	// Raw verdict: the probe succeeded (up). The flip happens at save time,
	// exactly the seam the checkworker uses before persisting.
	raw := models.NewResult(org.UID, check.UID, models.ResultStatusUp, 0)
	raw.Output = models.JSONMap{checkerdef.OutputKeyMessage: "target answered 200 OK"}
	resultinvert.ApplyInverted(check, raw)
	r.Equal(models.ResultStatusDown, models.ResultStatus(*raw.Status), "an inverted check's up is stored as down")

	r.NoError(dbSvc.CreateResult(ctx, raw))
	r.NoError(svc.ProcessCheckResult(context.Background(), check, raw))

	incident, err := dbSvc.FindActiveIncidentByCheckUID(ctx, check.UID)
	r.NoError(err)
	r.NotNil(incident, "a flipped up must open an incident on an inverted check")

	reason := incident.FailureReason()
	r.Equal(resultinvert.ExpectedFailureWording, reason,
		"the incident's failure_reason must read the expected-failure sentence")
	r.Contains(reason, "Expected the check to fail, but it succeeded")

	// The details snapshot carries the sentence too (it is what notifications
	// and the incident detail view render).
	details, err := json.Marshal(incident.Details)
	r.NoError(err)
	r.Contains(string(details), resultinvert.ExpectedFailureWording)
}
