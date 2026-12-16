package auditstream_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/opsnotify"
)

var errDatabaseDown = errors.New("database down")

// flakyDB fails chosen calls on top of a real database.
type flakyDB struct {
	db.Service

	failList, failGet, failUpdate, failClaim, failClear, failGetOrg bool
	// createErr is returned by CreateAuditStream; createFirst creates the
	// row anyway (a replica that won the race).
	createErr   error
	createFirst bool
}

func (f *flakyDB) ListSystemAuditStreams(ctx context.Context) ([]*models.AuditStream, error) {
	if f.failList {
		return nil, errDatabaseDown
	}

	return f.Service.ListSystemAuditStreams(ctx)
}

func (f *flakyDB) GetAuditStreamBySystemSink(ctx context.Context, sink string) (*models.AuditStream, error) {
	if f.failGet {
		return nil, errDatabaseDown
	}

	return f.Service.GetAuditStreamBySystemSink(ctx, sink)
}

func (f *flakyDB) CreateAuditStream(ctx context.Context, stream *models.AuditStream) error {
	if f.createErr == nil {
		return f.Service.CreateAuditStream(ctx, stream)
	}

	if f.createFirst {
		if err := f.Service.CreateAuditStream(ctx, stream); err != nil {
			return err
		}
	}

	return f.createErr
}

func (f *flakyDB) UpdateAuditStreamConfig(
	ctx context.Context, uid string, update *models.AuditStreamConfigUpdate,
) error {
	if f.failUpdate {
		return errDatabaseDown
	}

	return f.Service.UpdateAuditStreamConfig(ctx, uid, update)
}

func (f *flakyDB) ClaimAuditStreamNotice(ctx context.Context, uid string, seen int, now time.Time) (bool, error) {
	if f.failClaim {
		return false, errDatabaseDown
	}

	return f.Service.ClaimAuditStreamNotice(ctx, uid, seen, now)
}

func (f *flakyDB) ClearAuditStreamNotice(ctx context.Context, uid string) (bool, error) {
	if f.failClear {
		return false, errDatabaseDown
	}

	return f.Service.ClearAuditStreamNotice(ctx, uid)
}

func (f *flakyDB) GetOrganization(ctx context.Context, uid string) (*models.Organization, error) {
	if f.failGetOrg {
		return nil, errDatabaseDown
	}

	return f.Service.GetOrganization(ctx, uid)
}

func TestReconcileSystemStreamsDatabaseErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	must := require.New(t)
	now := time.Now().UTC()
	on := []auditstream.SystemStreamSpec{{Sink: models.SystemSinkOTLP, Enabled: true, Categories: []string{"member"}}}
	off := []auditstream.SystemStreamSpec{{Sink: models.SystemSinkOTLP}}
	other := []auditstream.SystemStreamSpec{{Sink: models.SystemSinkOTLP, Enabled: true, Categories: []string{"auth"}}}

	dbSvc := &flakyDB{Service: newSQLiteDB(t)}

	dbSvc.failGet = true
	must.ErrorIs(auditstream.ReconcileSystemStreams(ctx, dbSvc, on, now, nil), errDatabaseDown)

	dbSvc.failGet = false
	dbSvc.createErr = errDatabaseDown
	must.ErrorIs(auditstream.ReconcileSystemStreams(ctx, dbSvc, on, now, nil), errDatabaseDown)

	// Another replica created it first: not an error.
	dbSvc.createFirst = true
	must.NoError(auditstream.ReconcileSystemStreams(ctx, dbSvc, on, now, nil))

	stream, err := dbSvc.GetAuditStreamBySystemSink(ctx, models.SystemSinkOTLP)
	must.NoError(err)
	must.NotNil(stream)

	dbSvc.failUpdate = true
	must.ErrorIs(auditstream.ReconcileSystemStreams(ctx, dbSvc, other, now, nil), errDatabaseDown)
	must.ErrorIs(auditstream.ReconcileSystemStreams(ctx, dbSvc, off, now, nil), errDatabaseDown)

	dbSvc.failUpdate = false
	must.NoError(auditstream.ReconcileSystemStreams(ctx, dbSvc, off, now, nil))

	dbSvc.failUpdate = true
	must.ErrorIs(auditstream.ReconcileSystemStreams(ctx, dbSvc, on, now, nil), errDatabaseDown)
}

// A sink the resolver does not know leaves the stream waiting; an
// organization that cannot be read still goes out with its uid.
func TestSystemStreamUnknownSinkAndUnreadableOrganization(t *testing.T) {
	t.Parallel()

	dbSvc := &flakyDB{Service: newSQLiteDB(t)}
	f := newSystemFixture(t, dbSvc, []string{"member"})
	must := require.New(t)
	evt := f.addEvent(t, f.orgs[1], models.EventTypeMemberJoined, time.Second)

	resolve := f.engine.SystemSinks
	f.engine.SystemSinks = func(string) (auditstream.Sink, *auditstream.Target, bool) { return nil, nil, false }
	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Empty(f.sink.got)

	f.engine.SystemSinks = resolve
	dbSvc.failGetOrg = true
	must.NoError(f.engine.Run(t.Context(), f.stream.UID))
	must.Len(f.sink.got, 1)
	must.Equal(evt.UID, f.sink.got[0].UID)
	must.Equal(f.orgs[1].UID, f.sink.got[0].Organization.UID)
	must.Empty(f.sink.got[0].Organization.Slug)
}

func TestSystemNotifierDatabaseErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	must := require.New(t)
	dbSvc := &flakyDB{Service: newSQLiteDB(t)}
	f := newSystemFixture(t, dbSvc, []string{"member"})
	f.subscribe(t)

	logs := &bytes.Buffer{}
	notifier := &auditstream.SystemNotifier{
		DB: dbSvc, Notify: f.notices.notify, Logger: slog.New(slog.NewTextHandler(logs, nil)),
	}

	dbSvc.failList = true
	_, err := notifier.Notices(ctx, time.Now())
	must.ErrorIs(err, errDatabaseDown)

	dbSvc.failList = false

	f.addEvent(t, f.orgs[0], models.EventTypeMemberJoined, time.Second)
	f.sink.fail = func(int) error { return errReceiverDown }
	must.NoError(f.engine.Run(ctx, f.stream.UID))

	failing := f.reload(t)

	dbSvc.failClaim = true
	sent, err := notifier.Notices(ctx, failing.FailingSince.Add(time.Hour))
	must.NoError(err)
	must.Zero(sent)
	must.Contains(logs.String(), "claiming the failing notice failed")

	// Never told failing: no recovery notice.
	notifier.Recovered(ctx, failing, time.Now())
	must.Empty(f.notices.got)

	dbSvc.failClaim = false
	sent, err = notifier.Notices(ctx, failing.FailingSince.Add(time.Hour))
	must.NoError(err)
	must.Equal(1, sent)
	// No base URL: no link. No retention resolver: kept forever.
	must.Empty(f.notices.got[0].URL)

	dbSvc.failClear = true
	notifier.Recovered(ctx, failing, time.Now())
	must.Contains(logs.String(), "clearing the notice failed")
	must.Len(f.notices.got, 1)

	// The failing date is gone: the first notice date stands for it.
	dbSvc.failClear = false
	told := f.reload(t)
	told.FailingSince = nil
	notifier.Recovered(ctx, told, time.Now())
	must.Len(f.notices.got, 2)
	must.Equal(opsnotify.AuditStreamNoticeRecovered, f.notices.kinds()[1])
}

// Without a default organization the notice has no link.
func TestSystemNotifierLinkWithoutDefaultOrganization(t *testing.T) {
	t.Parallel()

	dbSvc := newSQLiteDB(t)
	raised := &notices{}
	require.NoError(t, dbSvc.SetSystemParameter(t.Context(), opsnotify.ParamOperatorNotifications, map[string]any{
		"enabled":    true,
		"recipients": []map[string]any{{"userUid": "operator-1", "events": []string{opsnotify.EventAuditStreamFailing}}},
	}, false))

	stream := models.NewSystemAuditStream(models.SystemSinkSyslog, nil, time.Now())
	notifier := &auditstream.SystemNotifier{DB: dbSvc, BaseURL: "https://ping.acme.com", Notify: raised.notify}
	notifier.RetentionGap(t.Context(), stream, time.Now().Add(-time.Hour), time.Now())

	require.Len(t, raised.got, 1)
	require.Empty(t, raised.got[0].URL)
}
