package datakey

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/crypto/masterkey"
	"github.com/fclairamb/solidping/server/internal/db"
)

var errBoom = errors.New("boom")

// openedBy returns the plaintext secret of every envelope a location holds for
// a scope, opened with a fresh service (so no cache is shared with the writer).
func (w *world) envelopes(ctx context.Context, t *testing.T, loc *Location, scope Scope) []string {
	t.Helper()
	r := require.New(t)

	rewrite := loc.rewrite
	if rewrite == nil {
		rewrite = rewriteValue
	}

	var out []string

	after := ""

	for {
		items, err := loc.source.list(ctx, w.db.DB(), scope, after, 50)
		r.NoError(err)

		if len(items) == 0 {
			return out
		}

		after = items[len(items)-1].ID

		for _, it := range items {
			_, _, err := rewrite(it.Value, func(env string) (string, bool, error) {
				out = append(out, env)

				return env, false, nil
			})
			r.NoError(err)
		}
	}
}

// requireReadable opens every envelope of every location with a fresh service
// and checks it carries the expected plaintext and the new data key id.
func (w *world) requireReadable(ctx context.Context, t *testing.T, scope Scope, wantID string) {
	t.Helper()
	r := require.New(t)

	svc := credentials.NewServiceWithRing(w.ring, credentials.NewParamStore(w.db))
	sealer := credentials.NewSystemSealerWithRing(w.ring, w.db)

	for _, loc := range For(scope) {
		envelopes := w.envelopes(ctx, t, loc, scope)
		r.NotEmpty(envelopes, loc.Kind)

		for _, env := range envelopes {
			var (
				got map[string]any
				err error
			)

			want := loc.Kind

			switch {
			case loc.Kind == "jobs.config" && !scope.System(), loc.Org && !scope.System():
				want += "/" + scope.Name
				got, err = svc.DecryptForOrg(ctx, scope.OrgUID, env)
			default:
				got, err = sealer.Open(ctx, env)
			}

			r.NoError(err, loc.Kind)
			r.Equal(want, got["secret"], loc.Kind)
			r.Equal(wantID, credentials.EnvelopeDKID(env), loc.Kind)
		}
	}
}

func runRotateEveryKind(t *testing.T, dbSvc db.Service) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	w := newWorld(ctx, t, dbSvc, newKey(t))
	rotator := &Rotator{DB: dbSvc.DB(), Ring: w.ring}

	scopes := make([]Scope, 0, 1+len(w.orgs))
	scopes = append(scopes, Scope{Name: "system"})

	for _, org := range w.orgs {
		scopes = append(scopes, Scope{OrgUID: org.UID, Name: org.Slug})
	}

	listed, err := rotator.OrgScopes(ctx)
	r.NoError(err)
	r.Len(listed, 2)

	covered := map[string]int{}

	for _, scope := range scopes {
		oldRow, err := loadRow(ctx, dbSvc.DB(), scope, currentKeyOf(scope))
		r.NoError(err)
		r.NotNil(oldRow)

		oldDEK, err := w.ring.UnwrapDEK(oldRow.wrapped)
		r.NoError(err)

		oldEnvelopes := map[string][]string{}
		for _, loc := range For(scope) {
			oldEnvelopes[loc.Kind] = w.envelopes(ctx, t, loc, scope)
		}

		result, err := rotator.Rotate(ctx, scope)
		r.NoError(err)
		r.True(result.PreviousDeleted)
		r.False(result.Resumed)
		r.NotEqual(result.OldID, result.NewID)
		r.Equal(credentials.DEKID(oldDEK), result.OldID)

		for _, loc := range For(scope) {
			r.Positive(result.Reencrypted[loc.Kind], "%s re-encrypted for %s", loc.Kind, scope.Name)
			covered[loc.Kind] += result.Reencrypted[loc.Kind]
		}

		w.requireReadable(ctx, t, scope, result.NewID)

		// The previous key is gone, and the old key alone opens nothing now.
		_, previousKey := keys(scope)
		prev, err := loadRow(ctx, dbSvc.DB(), scope, previousKey)
		r.NoError(err)
		r.Nil(prev)

		oldOnly := credentials.NewDEKSet(oldDEK, nil)

		for kind, envelopes := range oldEnvelopes {
			for _, env := range envelopes {
				_, _, resealErr := oldOnly.CurrentOnly().Reseal(env)
				r.NoError(resealErr, kind) // opens: it is the old dump
			}
		}

		current, err := loadRow(ctx, dbSvc.DB(), scope, currentKeyOf(scope))
		r.NoError(err)
		newDEK, err := w.ring.UnwrapDEK(current.wrapped)
		r.NoError(err)

		for kind, envelopes := range oldEnvelopes {
			for _, env := range envelopes {
				_, _, resealErr := credentials.NewDEKSet(newDEK, nil).Reseal(env)
				r.Error(resealErr, "the new key does not open the old dump (%s)", kind)
			}
		}
	}

	for _, loc := range Locations() {
		r.Positive(covered[loc.Kind], loc.Kind)
	}
}

func currentKeyOf(scope Scope) string {
	current, _ := keys(scope)

	return current
}

func TestRotateEveryKindSQLite(t *testing.T) {
	t.Parallel()

	runRotateEveryKind(t, newSQLite(t))
}

func TestRotateEveryKindPostgres(t *testing.T) {
	t.Parallel()

	runRotateEveryKind(t, newPostgres(t))
}

func runResume(t *testing.T, dbSvc db.Service) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	w := newWorld(ctx, t, dbSvc, newKey(t))
	scope := Scope{OrgUID: w.orgs[0].UID, Name: "acme"}

	batches := 0
	killed := &Rotator{DB: dbSvc.DB(), Ring: w.ring, Opts: Options{
		BatchSize: 1,
		AfterBatch: func(string, int) error {
			batches++
			if batches == 2 {
				return errBoom
			}

			return nil
		},
	}}

	_, err := killed.Rotate(ctx, scope)
	r.ErrorIs(err, errBoom)

	// Interrupted: the previous key is still there and some values moved.
	_, previousKey := keys(scope)
	prev, err := loadRow(ctx, dbSvc.DB(), scope, previousKey)
	r.NoError(err)
	r.NotNil(prev)

	svc := credentials.NewServiceWithRing(w.ring, credentials.NewParamStore(dbSvc))

	for _, loc := range For(scope) {
		for _, env := range w.envelopes(ctx, t, loc, scope) {
			got, openErr := svc.DecryptForOrg(ctx, scope.OrgUID, env)
			r.NoError(openErr, "every value stays readable mid-rotation: %s", loc.Kind)
			r.Contains(got["secret"], "acme")
		}
	}

	current, err := loadRow(ctx, dbSvc.DB(), scope, currentKeyOf(scope))
	r.NoError(err)
	newDEK, err := w.ring.UnwrapDEK(current.wrapped)
	r.NoError(err)

	resumed, err := (&Rotator{DB: dbSvc.DB(), Ring: w.ring, Opts: Options{BatchSize: 1}}).Rotate(ctx, scope)
	r.NoError(err)
	r.True(resumed.Resumed)
	r.True(resumed.PreviousDeleted)
	r.Equal(credentials.DEKID(newDEK), resumed.NewID, "resuming keeps the key the interrupted run generated")

	w.requireReadable(ctx, t, scope, resumed.NewID)

	// Idempotent once finished: a new run is a new rotation, not a failure.
	again, err := (&Rotator{DB: dbSvc.DB(), Ring: w.ring}).Rotate(ctx, scope)
	r.NoError(err)
	r.False(again.Resumed)
	r.NotEqual(resumed.NewID, again.NewID)
	w.requireReadable(ctx, t, scope, again.NewID)
}

func TestRotateResumeSQLite(t *testing.T) {
	t.Parallel()

	runResume(t, newSQLite(t))
}

func TestRotateResumePostgres(t *testing.T) {
	t.Parallel()

	runResume(t, newPostgres(t))
}

func TestRotateKeepsPreviousWhileInUse(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	w := newWorld(ctx, t, dbSvc, newKey(t))
	scope := Scope{OrgUID: w.orgs[0].UID, Name: "acme"}

	var oldEnvelope string

	for _, loc := range For(scope) {
		if loc.Kind == "checks.config_private" {
			oldEnvelope = w.envelopes(ctx, t, loc, scope)[0]
		}
	}

	// A process that had not reloaded the key writes under the old one after
	// the re-encryption passes: the verification must refuse to drop the key.
	rotator := &Rotator{DB: dbSvc.DB(), Ring: w.ring}
	rotator.beforeVerify = func() {
		w.exec(ctx, t, "UPDATE checks SET config_private = ? WHERE organization_uid = ?", oldEnvelope, scope.OrgUID)
	}

	result, err := rotator.Rotate(ctx, scope)
	r.ErrorIs(err, ErrStillInUse)
	r.False(result.PreviousDeleted)

	_, previousKey := keys(scope)
	prev, err := loadRow(ctx, dbSvc.DB(), scope, previousKey)
	r.NoError(err)
	r.NotNil(prev, "the previous key is kept")

	// Running again finishes it.
	again, err := (&Rotator{DB: dbSvc.DB(), Ring: w.ring}).Rotate(ctx, scope)
	r.NoError(err)
	r.True(again.Resumed)
	r.True(again.PreviousDeleted)
	w.requireReadable(ctx, t, scope, again.NewID)
}

func TestRotateErrors(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc := newSQLite(t)
	w := newWorld(ctx, t, dbSvc, newKey(t))

	_, err := (&Rotator{DB: dbSvc.DB(), Ring: &credentials.KeyRing{}}).Rotate(ctx, Scope{})
	r.ErrorIs(err, ErrDisabled)

	// An org nobody sealed anything for has no data key.
	_, err = (&Rotator{DB: dbSvc.DB(), Ring: w.ring}).Rotate(ctx, Scope{OrgUID: "00000000-0000-0000-0000-000000000000"})
	r.ErrorIs(err, ErrNoDataKey)

	// A master key that does not open the data key.
	other, keyErr := credentials.NewKeyRing(newKey(t))
	r.NoError(keyErr)
	_, err = (&Rotator{DB: dbSvc.DB(), Ring: other}).Rotate(ctx, Scope{})
	r.ErrorIs(err, credentials.ErrKeyNotLoaded)

	// A sealed value no held data key opens aborts the run, naming the row.
	stranger := `{"v":1,"alg":"AES-256-GCM","dkid":"deadbeef","nonce":"AAAA","ct":"AAAA"}`
	w.exec(ctx, t, "UPDATE app_settings SET value = ?", marker(t, stranger))
	_, err = (&Rotator{DB: dbSvc.DB(), Ring: w.ring}).Rotate(ctx, Scope{})
	r.ErrorIs(err, credentials.ErrDataKeyNotHeld)
	r.ErrorContains(err, "app_settings.value")

	// A canceled context stops the settle wait.
	canceled, cancel := context.WithCancel(ctx)
	cancel()

	settling := &Rotator{DB: dbSvc.DB(), Ring: w.ring, Opts: Options{Settle: time.Hour}}
	_, err = settling.Rotate(canceled, Scope{OrgUID: w.orgs[0].UID})
	r.Error(err)
}

func TestResult(t *testing.T) {
	t.Parallel()

	result := &Result{Reencrypted: map[string]int{"a": 2, "b": 3}}
	require.Equal(t, 5, result.Total())
}

// A master key rotation in the middle of a data key rotation re-wraps the
// previous data key too, so the old master key can be dropped afterwards.
func TestMasterKeyRewrapCoversPreviousDataKey(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	oldMaster := newKey(t)
	dbSvc := newSQLite(t)
	w := newWorld(ctx, t, dbSvc, oldMaster)
	scope := Scope{OrgUID: w.orgs[0].UID, Name: "acme"}

	_, err := (&Rotator{DB: dbSvc.DB(), Ring: w.ring, Opts: Options{
		AfterBatch: func(string, int) error { return errBoom },
	}}).Rotate(ctx, scope)
	r.ErrorIs(err, errBoom)

	newRing, err := credentials.NewKeyRing(newKey(t), oldMaster)
	r.NoError(err)

	rewrapper := &masterkey.Rewrapper{DB: dbSvc.DB(), Ring: newRing}
	before, err := rewrapper.Inspect(ctx)
	r.NoError(err)
	r.Equal(4, before.Total, "two current keys, the system one, and the previous key of acme")

	_, err = rewrapper.Rewrap(ctx)
	r.NoError(err)

	// Now only the new master key is needed to finish the data key rotation.
	onlyNew := newRing.CurrentOnly()
	result, err := (&Rotator{DB: dbSvc.DB(), Ring: onlyNew}).Rotate(ctx, scope)
	r.NoError(err)
	r.True(result.Resumed)

	w.ring = onlyNew
	w.requireReadable(ctx, t, scope, result.NewID)
}

func TestRotateDatabaseErrors(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	// A table that cannot be listed aborts the run and keeps the previous key.
	dbSvc := newSQLite(t)
	w := newWorld(ctx, t, dbSvc, newKey(t))
	scope := Scope{OrgUID: w.orgs[0].UID, Name: "acme"}

	w.exec(ctx, t, "DROP TABLE status_page_subscriber")

	_, err := (&Rotator{DB: dbSvc.DB(), Ring: w.ring}).Rotate(ctx, scope)
	r.ErrorContains(err, "status_page_subscriber")

	_, previousKey := keys(scope)
	prev, err := loadRow(ctx, dbSvc.DB(), scope, previousKey)
	r.NoError(err)
	r.NotNil(prev)

	// A table that cannot be written.
	w.exec(ctx, t, "CREATE TABLE status_page_subscriber (uid text, organization_uid text, endpoint_private text)")
	w.exec(ctx, t, "CREATE TRIGGER no_write BEFORE UPDATE ON organization_providers"+
		" BEGIN SELECT RAISE(ABORT, 'read-only'); END")

	_, err = (&Rotator{DB: dbSvc.DB(), Ring: w.ring}).Rotate(ctx, scope)
	r.ErrorContains(err, "read-only")

	// A closed database.
	closed := newSQLite(t)
	require.NoError(t, closed.Close())

	_, err = (&Rotator{DB: closed.DB(), Ring: w.ring}).OrgScopes(ctx)
	r.Error(err)

	_, err = (&Rotator{DB: closed.DB(), Ring: w.ring}).Rotate(ctx, Scope{})
	r.Error(err)
}
