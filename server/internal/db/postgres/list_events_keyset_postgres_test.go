package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestListEventsKeysetPagination_Postgres walks the whole event list page by
// page through the (created_at, uid) cursor, in both directions, with several
// rows sharing one created_at. The redundant `created_at >= cursor` bound must
// neither drop nor repeat a row at a page boundary.
func TestListEventsKeysetPagination_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, &Config{Embedded: true, Port: testsupport.FreePort(t), RunMode: runModeTest})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	org := models.NewOrganization("keyset-org", "Keyset Org")
	r.NoError(svc.CreateOrganization(ctx, org))

	base := time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)
	want := 0

	// 4 distinct timestamps, 3 rows each: every page boundary lands on ties.
	for step := range 4 {
		for range 3 {
			evt := models.NewEvent(org.UID, models.EventTypeMemberInvited, models.ActorTypeSystem)
			evt.CreatedAt = base.Add(time.Duration(step) * time.Second)
			r.NoError(svc.CreateEvent(ctx, evt))

			want++
		}
	}

	for _, ascending := range []bool{true, false} {
		filter := &models.ListEventsFilter{OrganizationUID: org.UID, Ascending: ascending, Limit: 5}
		seen := map[string]bool{}

		var all []*models.Event

		for range 10 {
			page, listErr := svc.ListEvents(ctx, filter)
			r.NoError(listErr)

			if len(page) == 0 {
				break
			}

			for _, evt := range page {
				r.False(seen[evt.UID], "event %s returned twice (ascending=%v)", evt.UID, ascending)
				seen[evt.UID] = true
			}

			all = append(all, page...)
			last := page[len(page)-1]
			ts, uid := last.CreatedAt, last.UID
			filter.CursorTimestamp, filter.CursorUID = &ts, &uid
		}

		r.Len(all, want, "every event is visited exactly once (ascending=%v)", ascending)

		for i := 1; i < len(all); i++ {
			if ascending {
				r.False(all[i].CreatedAt.Before(all[i-1].CreatedAt))
			} else {
				r.False(all[i].CreatedAt.After(all[i-1].CreatedAt))
			}
		}
	}
}
