package app

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestSystemAuditStreamsEndpoints drives GET /api/v1/system/audit-streams and
// POST /api/v1/system/audit-streams/:sink/retry through the real route table
// (spec 2026-12-16-07 §4).
func TestSystemAuditStreamsEndpoints(t *testing.T) {
	t.Parallel()

	env := newImpersonationEnv(t, false)
	r := require.New(t)
	ctx := context.Background()
	db := env.server.dbService

	// Nothing configured: an empty list.
	status, body := env.do(http.MethodGet, "/api/v1/system/audit-streams", env.adminToken, "")
	r.Equal(http.StatusOK, status)
	r.Empty(body["data"])

	start := time.Now().Add(-time.Hour)
	r.NoError(auditstream.ReconcileSystemStreams(ctx, db, []auditstream.SystemStreamSpec{
		{Sink: models.SystemSinkSyslog, Enabled: true, Categories: []string{"member"}},
		{Sink: models.SystemSinkOTLP, Enabled: true, Categories: []string{"auth"}},
	}, start, nil))

	syslogStream, err := db.GetAuditStreamBySystemSink(ctx, models.SystemSinkSyslog)
	r.NoError(err)

	evt := models.NewEvent(env.orgB.UID, models.EventTypeMemberJoined, models.ActorTypeSystem)
	r.NoError(db.CreateEvent(ctx, evt))

	owner := "test-owner"
	won, err := db.ClaimAuditStreamLease(ctx, syslogStream.UID, owner, time.Now().Add(time.Minute), time.Now())
	r.NoError(err)
	r.True(won)
	r.NoError(db.SaveAuditStreamFailure(ctx, &models.AuditStreamFailure{
		UID: syslogStream.UID, LeaseOwner: owner, ConsecutiveFailures: 2, FailingSince: start,
		Error: "connecting to collector.acme.internal:6514: connection refused", At: time.Now(),
		EventUID: evt.UID, EventType: string(evt.EventType), NextAttemptAt: time.Now().Add(time.Hour),
	}))

	// An org admin is refused.
	status, _ = env.do(http.MethodGet, "/api/v1/system/audit-streams", env.memberToken, "")
	r.Equal(http.StatusForbidden, status)

	status, _ = env.do(http.MethodPost, "/api/v1/system/audit-streams/syslog/retry", env.memberToken, "")
	r.Equal(http.StatusForbidden, status)

	// The super admin reads both streams, in sink order, with their status.
	status, body = env.do(http.MethodGet, "/api/v1/system/audit-streams", env.adminToken, "")
	r.Equal(http.StatusOK, status)

	data, ok := body["data"].([]any)
	r.True(ok)
	r.Len(data, 2)

	otlpItem, ok := data[0].(map[string]any)
	r.True(ok)
	r.Equal("otlp", otlpItem["sink"])
	r.Equal([]any{"auth"}, otlpItem["categories"])
	otlpStatus, ok := otlpItem["status"].(map[string]any)
	r.True(ok)
	r.Equal("active", otlpStatus["state"])

	syslogItem, ok := data[1].(map[string]any)
	r.True(ok)
	r.Equal("syslog", syslogItem["sink"])

	syslogStatus, ok := syslogItem["status"].(map[string]any)
	r.True(ok)
	r.Equal("failing", syslogStatus["state"])
	r.InDelta(2, syslogStatus["consecutiveFailures"], 0)
	r.InDelta(1, syslogStatus["pendingCount"], 0)
	r.NotEmpty(syslogStatus["failingSince"])
	lastError, ok := syslogStatus["lastError"].(map[string]any)
	r.True(ok)
	r.Contains(lastError["error"], "connection refused")
	r.Equal(evt.UID, lastError["eventUid"])

	// Retry makes the stream due now.
	status, _ = env.do(http.MethodPost, "/api/v1/system/audit-streams/syslog/retry", env.adminToken, "")
	r.Equal(http.StatusNoContent, status)

	retried, err := db.GetAuditStream(ctx, syslogStream.UID)
	r.NoError(err)
	r.False(retried.NextAttemptAt.After(time.Now()))

	// A sink with no enabled stream is a 404.
	r.NoError(auditstream.ReconcileSystemStreams(ctx, db, []auditstream.SystemStreamSpec{
		{Sink: models.SystemSinkOTLP, Enabled: false},
	}, time.Now(), nil))

	status, _ = env.do(http.MethodPost, "/api/v1/system/audit-streams/otlp/retry", env.adminToken, "")
	r.Equal(http.StatusNotFound, status)

	status, body = env.do(http.MethodGet, "/api/v1/system/audit-streams", env.adminToken, "")
	r.Equal(http.StatusOK, status)
	r.Len(body["data"], 1, "a disabled stream is not listed")
}
