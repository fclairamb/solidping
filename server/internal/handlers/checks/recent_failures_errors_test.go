package checks_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

var errRecentInjected = errors.New("injected")

// failingRecentDB fails one of the reads of GET /checks/recent-failures, or
// drops a check between two of them.
type failingRecentDB struct {
	db.Service
	fail string
}

func (f *failingRecentDB) GetOrgParameter(ctx context.Context, orgUID, key string) (*models.Parameter, error) {
	if f.fail == "policy" {
		return nil, errRecentInjected
	}

	return f.Service.GetOrgParameter(ctx, orgUID, key)
}

func (f *failingRecentDB) ListNeverWorkedSampleUIDs(ctx context.Context, orgUID string) ([]string, error) {
	if f.fail == "samples" {
		return nil, errRecentInjected
	}

	return f.Service.ListNeverWorkedSampleUIDs(ctx, orgUID)
}

func (f *failingRecentDB) ListRecentFailures(
	ctx context.Context, orgUID string, filter *models.ListChecksFilter, opts *models.RecentFailuresOptions,
) ([]models.CheckRecentFailures, int, error) {
	if f.fail == "failures" {
		return nil, 0, errRecentInjected
	}

	return f.Service.ListRecentFailures(ctx, orgUID, filter, opts)
}

func (f *failingRecentDB) GetChecksByUIDs(
	ctx context.Context, orgUID string, checkUIDs []string,
) (map[string]*models.Check, error) {
	switch f.fail {
	case "checks":
		return nil, errRecentInjected
	case "gone":
		return map[string]*models.Check{}, nil
	default:
		return f.Service.GetChecksByUIDs(ctx, orgUID, checkUIDs)
	}
}

func (f *failingRecentDB) ListIncidents(
	ctx context.Context, filter *models.ListIncidentsFilter,
) ([]*models.Incident, int64, error) {
	if f.fail == "incidents" {
		return nil, 0, errRecentInjected
	}

	return f.Service.ListIncidents(ctx, filter)
}

func TestGetRecentFailuresDatabaseErrors(t *testing.T) {
	t.Parallel()

	_, dbSvc, org := newStatsService(t, "recent-db-errors")
	check := seedRecentCheck(t, dbSvc, org.UID, "failing")
	seedRecentRun(t, dbSvc, check, models.ResultStatusDown, time.Minute)

	newRouterSvc := func(fail string) *checks.Service {
		return checks.NewService(
			&failingRecentDB{Service: dbSvc, fail: fail}, notifier.NewLocalEventNotifier(), disabledCreds(t), nil)
	}

	for _, fail := range []string{"policy", "samples", "failures", "checks", "incidents"} {
		code, body := getJSON(t, recentFailuresRouter(newRouterSvc(fail)),
			"/api/v1/orgs/"+org.Slug+"/checks/recent-failures")
		require.Equal(t, http.StatusInternalServerError, code, fail+": "+string(body))
	}

	// A check deleted between the two reads is skipped.
	response := getRecentFailures(t, recentFailuresRouter(newRouterSvc("gone")), org.Slug, "")
	require.Empty(t, response.Data)
}
