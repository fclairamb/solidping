package availability

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

var errParamBoom = errors.New("parameter store down")

// paramFailingDB fails only the org-parameter read, so the org and check
// lookups before it still succeed and the error branch after them is reached.
type paramFailingDB struct {
	db.Service
}

func (paramFailingDB) GetOrgParameter(context.Context, string, string) (*models.Parameter, error) {
	return nil, errParamBoom
}

func TestAvailability_MaintenanceParamReadFails(t *testing.T) {
	t.Parallel()

	f := newBucketsFixture(t, "avail-param-err")
	svc := NewService(paramFailingDB{Service: f.db}, f.svc.cfg)
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Hour)

	_, err := svc.GetAvailabilityBuckets(ctx, f.org.Slug, f.check.UID, &GetAvailabilityBucketsOptions{
		From: now.Add(-time.Hour), To: now, Bucket: time.Hour,
	})
	require.ErrorIs(t, err, errParamBoom)

	_, err = svc.GetOrgAvailabilityBuckets(ctx, f.org.Slug, &GetOrgAvailabilityBucketsOptions{
		From: now.Add(-time.Hour), To: now, Bucket: time.Hour, CheckUIDs: []string{f.check.UID},
	})
	require.ErrorIs(t, err, errParamBoom)

	_, err = svc.GetAvailability(ctx, f.org.Slug, f.check.UID, &GetAvailabilityOptions{Periods: []string{"7d"}})
	require.ErrorIs(t, err, errParamBoom)
}
