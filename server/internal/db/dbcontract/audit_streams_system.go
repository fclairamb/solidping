package dbcontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runSystemAuditStreams covers the server-wide audit streams (spec
// 2026-12-16-07): the row without organization or integration, its lookups,
// and the cross-organization forward read the engine delivers them with.
func runSystemAuditStreams(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	start := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	stream := models.NewSystemAuditStream(models.SystemSinkSyslog, []string{categoryAuth, categoryMember}, start)
	must.NoError(svc.CreateAuditStream(ctx, stream))

	got, err := svc.GetAuditStreamBySystemSink(ctx, models.SystemSinkSyslog)
	must.NoError(err)
	must.NotNil(got)
	must.Equal(stream.UID, got.UID)
	must.Nil(got.OrganizationUID)
	must.Nil(got.IntegrationUID)
	must.True(got.CursorAt.Equal(start))

	missing, err := svc.GetAuditStreamBySystemSink(ctx, models.SystemSinkOTLP)
	must.NoError(err)
	must.Nil(missing)

	listed, err := svc.ListSystemAuditStreams(ctx)
	must.NoError(err)
	must.Len(listed, 1)
	must.Equal(models.SystemSinkSyslog, *listed[0].SystemSink)

	// A second row for the same sink is refused by the unique index.
	must.Error(svc.CreateAuditStream(ctx, models.NewSystemAuditStream(models.SystemSinkSyslog, nil, start)))

	runCrossOrganizationRead(t, fix, stream)

	must.NoError(svc.DeleteAuditStream(ctx, stream.UID))
}

// runCrossOrganizationRead checks ListEventsAcrossOrganizations: the events of
// every organization in global (created_at, uid) order, with the stream's
// cursor, settle and category predicates and no organization predicate.
func runCrossOrganizationRead(t *testing.T, fix *fixture, stream *models.AuditStream) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	orgA := models.NewOrganization("contract-sys-a", "Contract Org System A")
	must.NoError(svc.CreateOrganization(ctx, orgA))

	orgB := models.NewOrganization("contract-sys-b", "Contract Org System B")
	must.NoError(svc.CreateOrganization(ctx, orgB))

	base := time.Now().Add(-10 * time.Minute).UTC().Truncate(time.Millisecond)
	newEvent := func(orgUID string, eventType models.EventType, offset time.Duration) *models.Event {
		evt := models.NewEvent(orgUID, eventType, models.ActorTypeSystem)
		evt.CreatedAt = base.Add(offset)
		must.NoError(svc.CreateEvent(ctx, evt))

		return evt
	}

	first := newEvent(orgB.UID, models.EventTypeMemberJoined, 0)
	second := newEvent(orgA.UID, models.EventTypeMemberJoined, time.Second)
	newEvent(orgA.UID, models.EventTypeAIUsage, 2*time.Second)
	third := newEvent(orgB.UID, models.EventTypeMemberJoined, 3*time.Second)
	newEvent(orgA.UID, models.EventTypeMemberJoined, time.Hour) // not settled

	cursorAt := base.Add(-time.Millisecond)
	cursorUID := "00000000-0000-0000-0000-000000000000"
	settled := base.Add(time.Minute)

	read := func(limit int) []string {
		rows, err := svc.ListEventsAcrossOrganizations(ctx, &models.ListEventsFilter{
			Ascending: true, CursorTimestamp: &cursorAt, CursorUID: &cursorUID, SettledBefore: &settled,
			EventTypePrefixes: stream.Categories, ExcludeEventTypes: models.AuditStreamExcludedTypes(),
			Limit: limit,
		})
		must.NoError(err)

		out := make([]string, 0, len(rows))
		for _, row := range rows {
			out = append(out, row.UID)
		}

		return out
	}

	must.Equal([]string{first.UID, second.UID, third.UID}, read(10))

	// The cursor resumes strictly after the last delivered event.
	cursorAt, cursorUID = second.CreatedAt, second.UID
	must.Equal([]string{third.UID}, read(10))

	// The org-scoped read is untouched: it still needs its organization.
	scoped, err := svc.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: orgA.UID, EventTypePrefixes: []string{categoryMember},
	})
	must.NoError(err)
	must.Len(scoped, 2)
}
