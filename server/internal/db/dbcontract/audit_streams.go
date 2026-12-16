package dbcontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// categoryMember is the event category the contract streams.
const (
	categoryMember = "member"
	categoryAuth   = "auth"
)

// runAuditStreams covers the audit stream rows (spec 2026-12-16-02): create and
// lookups, the admin config update, the due listing, the guarded lease, the
// progress / failure / release writes, and the event-filter predicates the
// engine reads the trail with.
//
//nolint:funlen // one contract group, read top to bottom
func runAuditStreams(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	conn := models.NewIntegration(fix.org.UID, models.ConnectionTypeWebhook, "siem")
	must.NoError(svc.CreateChannel(ctx, conn))

	start := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	stream := models.NewAuditStream(fix.org.UID, conn.UID, []string{categoryAuth, categoryMember}, start)
	stream.NextAttemptAt = start
	must.NoError(svc.CreateAuditStream(ctx, stream))

	got, err := svc.GetAuditStreamByIntegration(ctx, conn.UID)
	must.NoError(err)
	must.Equal(stream.UID, got.UID)
	must.Equal([]string{categoryAuth, categoryMember}, got.Categories)
	must.True(got.CursorAt.Equal(start))
	must.Empty(got.FoldState)

	missing, err := svc.GetAuditStream(ctx, "00000000-0000-0000-0000-000000000000")
	must.NoError(err)
	must.Nil(missing)

	missing, err = svc.GetAuditStreamByIntegration(ctx, fix.check.UID)
	must.NoError(err)
	must.Nil(missing)

	listed, err := svc.ListAuditStreamsByOrganization(ctx, fix.org.UID)
	must.NoError(err)
	must.Len(listed, 1)

	now := time.Now()

	due, err := svc.ListDueAuditStreams(ctx, now, 10)
	must.NoError(err)
	must.Len(due, 1)

	// The lease: one winner, the loser sees false, the due listing hides it.
	won, err := svc.ClaimAuditStreamLease(ctx, stream.UID, "a", now.Add(time.Minute), now)
	must.NoError(err)
	must.True(won)

	won, err = svc.ClaimAuditStreamLease(ctx, stream.UID, "b", now.Add(time.Minute), now)
	must.NoError(err)
	must.False(won)

	due, err = svc.ListDueAuditStreams(ctx, now, 10)
	must.NoError(err)
	must.Empty(due)

	// Progress by a caller that lost the lease is ignored.
	cursor := now.Add(-time.Minute).UTC().Truncate(time.Millisecond)
	must.NoError(svc.SaveAuditStreamProgress(ctx, &models.AuditStreamProgress{
		UID: stream.UID, LeaseOwner: "b", CursorAt: cursor, CursorUID: "evt-b",
		FoldState: map[string]models.AuditStreamFoldEntry{}, LeaseUntil: now.Add(time.Minute), At: now,
	}))

	got, err = svc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Empty(got.CursorUID)

	status := 503
	must.NoError(svc.SaveAuditStreamFailure(ctx, &models.AuditStreamFailure{
		UID: stream.UID, LeaseOwner: "a", ConsecutiveFailures: 2, FailingSince: now, Error: "status 503",
		At: now, Status: &status, EventUID: "evt-1", EventType: "member.joined", NextAttemptAt: now.Add(time.Minute),
	}))

	failing, err := svc.CountFailingAuditStreams(ctx)
	must.NoError(err)
	must.Equal(1, failing)

	got, err = svc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Equal(2, got.ConsecutiveFailures)
	must.Equal(503, *got.LastErrorStatus)
	must.Nil(got.LeaseOwner)

	won, err = svc.ClaimAuditStreamLease(ctx, stream.UID, "c", now.Add(time.Minute), now)
	must.NoError(err)
	must.True(won)

	must.NoError(svc.SaveAuditStreamProgress(ctx, &models.AuditStreamProgress{
		UID: stream.UID, LeaseOwner: "c", CursorAt: cursor, CursorUID: "evt-2",
		FoldState:  map[string]models.AuditStreamFoldEntry{"evt-2": {Count: 3, CreatedAt: cursor}},
		LeaseUntil: now.Add(time.Minute), Delivered: true, At: now,
	}))
	must.NoError(svc.ReleaseAuditStreamLease(ctx, stream.UID, "c", now))

	got, err = svc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Equal("evt-2", got.CursorUID)
	must.True(got.CursorAt.Equal(cursor))
	must.Equal(3, got.FoldState["evt-2"].Count)
	must.Zero(got.ConsecutiveFailures)
	must.Nil(got.LastError)
	must.NotNil(got.LastSuccessAt)
	must.Nil(got.LeaseOwner)

	// The admin config update: categories, stop, restart.
	disabled := false
	restartAt := now.UTC().Truncate(time.Millisecond)
	must.NoError(svc.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
		Categories: []string{"team"}, SetStop: true, StopAfterAt: now, StopReason: models.AuditStreamStopDisabled,
		Restart: true, CursorAt: restartAt, NextAttemptAt: &now,
	}))

	got, err = svc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Equal([]string{"team"}, got.Categories)
	must.Equal(models.AuditStreamStopDisabled, *got.StopReason)
	must.Empty(got.CursorUID)
	must.Empty(got.FoldState)

	must.NoError(svc.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
		Enabled: &disabled, ClearStop: true,
	}))

	got, err = svc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.False(got.Enabled)
	must.Nil(got.StopAfterAt)

	// A soft-deleted integration is still readable for the last word.
	must.NoError(svc.DeleteChannel(ctx, conn.UID))

	_, err = svc.GetChannel(ctx, conn.UID)
	must.Error(err)

	deleted, err := svc.GetChannelIncludingDeleted(ctx, conn.UID)
	must.NoError(err)
	must.NotNil(deleted.DeletedAt)

	must.NoError(svc.DeleteAuditStream(ctx, stream.UID))

	got, err = svc.GetAuditStream(ctx, stream.UID)
	must.NoError(err)
	must.Nil(got)

	runAuditStreamEventFilters(t, fix, conn.UID)
}

// runAuditStreamEventFilters checks the three event-filter predicates of the
// stream: the uid list, the excluded types and the own-target branch.
func runAuditStreamEventFilters(t *testing.T, fix *fixture, integrationUID string) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("contract-org-streams", "Contract Org Streams")
	must.NoError(svc.CreateOrganization(ctx, org))

	member := models.NewEvent(org.UID, models.EventTypeMemberJoined, models.ActorTypeSystem)
	usage := models.NewEvent(org.UID, models.EventTypeAIUsage, models.ActorTypeSystem)
	own := models.NewEvent(org.UID, models.EventTypeIntegrationUpdated, models.ActorTypeSystem)
	own.Payload["target_uid"] = integrationUID
	other := models.NewEvent(org.UID, models.EventTypeIntegrationUpdated, models.ActorTypeSystem)
	other.Payload["target_uid"] = "someone-else"

	for _, evt := range []*models.Event{member, usage, own, other} {
		must.NoError(svc.CreateEvent(ctx, evt))
	}

	uids := func(events []*models.Event) []string {
		out := make([]string, 0, len(events))
		for _, evt := range events {
			out = append(out, evt.UID)
		}

		return out
	}

	events, err := svc.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID, EventTypePrefixes: []string{categoryMember, "check"},
		ExcludeEventTypes: []models.EventType{models.EventTypeAIUsage},
		AlsoTargetUID:     integrationUID, AlsoTargetEventTypes: models.AuditStreamSelfTypes(),
	})
	must.NoError(err)
	must.ElementsMatch([]string{member.UID, own.UID}, uids(events))

	events, err = svc.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: org.UID, UIDs: []string{usage.UID, other.UID},
	})
	must.NoError(err)
	must.ElementsMatch([]string{usage.UID, other.UID}, uids(events))
}
