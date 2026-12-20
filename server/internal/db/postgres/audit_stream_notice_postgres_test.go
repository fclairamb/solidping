package postgres

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestAuditStreamNotice_Postgres pins the failing-notice queries on a real
// PostgreSQL backend (spec 2026-12-16-04): the failing streams are listed,
// concurrent claims of one notice produce one winner, a recovered stream is
// never claimed, and a disable clears the notice without a recovery.
func TestAuditStreamNotice_Postgres(t *testing.T) {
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

	org := models.NewOrganization("stream-notice-org", "Stream Notice Org")
	r.NoError(svc.CreateOrganization(ctx, org))

	conn := models.NewIntegration(org.UID, models.ConnectionTypeWebhook, "siem")
	r.NoError(svc.CreateChannel(ctx, conn))

	now := time.Now().UTC().Truncate(time.Microsecond)
	stream := models.NewAuditStream(org.UID, conn.UID, []string{"member"}, now)
	r.NoError(svc.CreateAuditStream(ctx, stream))

	listed, err := svc.ListFailingAuditStreams(ctx, 10)
	r.NoError(err)
	r.Empty(listed, "a healthy stream is no candidate")

	won, err := svc.ClaimAuditStreamNotice(ctx, stream.UID, 0, now)
	r.NoError(err)
	r.False(won, "a stream that is not failing is never claimed")

	owner := "job-1"
	_, err = svc.ClaimAuditStreamLease(ctx, stream.UID, owner, now.Add(time.Minute), now)
	r.NoError(err)
	r.NoError(svc.SaveAuditStreamFailure(ctx, &models.AuditStreamFailure{
		UID: stream.UID, LeaseOwner: owner, ConsecutiveFailures: 1, FailingSince: now,
		Error: "down", At: now, NextAttemptAt: now,
	}))

	listed, err = svc.ListFailingAuditStreams(ctx, 10)
	r.NoError(err)
	r.Len(listed, 1)

	const goroutines = 10

	var (
		wins atomic.Int64
		wg   sync.WaitGroup
	)

	for range goroutines {
		wg.Go(func() {
			if ok, claimErr := svc.ClaimAuditStreamNotice(ctx, stream.UID, 0, now.Add(time.Hour)); claimErr == nil && ok {
				wins.Add(1)
			}
		})
	}

	wg.Wait()
	r.Equal(int64(1), wins.Load())

	got, err := svc.GetAuditStream(ctx, stream.UID)
	r.NoError(err)
	r.Equal(1, got.NoticeCount)
	r.NotNil(got.FirstNoticeAt)

	cleared, err := svc.ClearAuditStreamNotice(ctx, stream.UID)
	r.NoError(err)
	r.True(cleared)

	cleared, err = svc.ClearAuditStreamNotice(ctx, stream.UID)
	r.NoError(err)
	r.False(cleared, "the recovery is sent once")

	won, err = svc.ClaimAuditStreamNotice(ctx, stream.UID, 0, now.Add(2*time.Hour))
	r.NoError(err)
	r.True(won)

	disabled := false
	r.NoError(svc.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{Enabled: &disabled}))

	got, err = svc.GetAuditStream(ctx, stream.UID)
	r.NoError(err)
	r.Nil(got.FirstNoticeAt)
	r.Nil(got.LastNoticeAt)
	r.Zero(got.NoticeCount)
}
