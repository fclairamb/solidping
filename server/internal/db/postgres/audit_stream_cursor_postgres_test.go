package postgres

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestAuditStreamFreshCursor_Postgres pins the forward read of a stream that
// has delivered nothing yet (spec 2026-12-16-02): its cursor is the enable
// time with no event uid. events.uid is a uuid column here, so comparing it
// with the empty uid failed with "invalid input syntax for type uuid", the
// sweep took the error for "nothing to deliver" and a fresh stream never
// delivered anything. SQLite compares text and never showed it.
func TestAuditStreamFreshCursor_Postgres(t *testing.T) {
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

	org := models.NewOrganization("stream-cursor-org", "Stream Cursor Org")
	r.NoError(svc.CreateOrganization(ctx, org))

	conn := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "siem")
	r.NoError(svc.CreateChannel(ctx, conn))

	enabledAt := time.Now().UTC().Truncate(time.Microsecond)
	r.NoError(svc.CreateAuditStream(ctx, models.NewAuditStream(org.UID, conn.UID, []string{"member"}, enabledAt)))

	addEvent := func(offset time.Duration) *models.Event {
		evt := models.NewEvent(org.UID, models.EventTypeMemberInvited, models.ActorTypeSystem)
		evt.CreatedAt = enabledAt.Add(offset)
		r.NoError(svc.CreateEvent(ctx, evt))

		return evt
	}

	addEvent(-time.Second) // before the enable: never part of the stream
	atEnable := addEvent(0)
	later := addEvent(time.Second)

	stream, err := svc.GetAuditStreamByIntegration(ctx, conn.UID)
	r.NoError(err)
	r.Empty(stream.CursorUID, "a fresh stream has no event uid in its cursor")

	got, err := svc.ListEvents(ctx, auditstream.EventFilter(stream, 10))
	r.NoError(err)

	uids := make([]string, 0, len(got))
	for _, evt := range got {
		uids = append(uids, evt.UID)
	}

	r.Equal([]string{atEnable.UID, later.UID}, uids,
		"a fresh stream reads from its enable time on, oldest first")

	// Once an event is delivered, its uid is the cursor and the read resumes
	// strictly after it.
	stream.CursorAt = atEnable.CreatedAt
	stream.CursorUID = atEnable.UID

	got, err = svc.ListEvents(ctx, auditstream.EventFilter(stream, 10))
	r.NoError(err)
	r.Len(got, 1)
	r.Equal(later.UID, got[0].UID)
}
