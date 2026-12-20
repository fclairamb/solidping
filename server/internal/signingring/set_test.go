package signingring_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
	"github.com/fclairamb/solidping/server/internal/signingring"
)

const sessionRetention = time.Hour

func newSet(t *testing.T) (*signingring.Set, *fakeClock) {
	t.Helper()

	clock := &fakeClock{now: time.Now().UTC().Truncate(time.Second)}
	set := signingring.NewSet(newSQLite(t), sessionRetention, retention)
	set.SetClock(clock.Now)

	return set, clock
}

// TestSetRingsAreIndependent: each type has its own active key, and a key of
// one ring never verifies for the other.
func TestSetRingsAreIndependent(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	set, _ := newSet(t)

	r.NoError(set.Bootstrap(ctx, ""))

	infos, err := set.List(ctx)
	r.NoError(err)
	r.Len(infos, 2)
	r.Equal(string(models.SigningKeyTypeSession), infos[0].Type)
	r.Equal(string(models.SigningKeyTypeLink), infos[1].Type)

	session, err := set.Session.Active(ctx)
	r.NoError(err)

	link, err := set.Link.Active(ctx)
	r.NoError(err)
	r.NotEqual(session.KID, link.KID)
	r.NotEqual(session.Secret, link.Secret)

	_, err = set.Session.Lookup(ctx, link.KID)
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	_, err = set.Link.Lookup(ctx, session.KID)
	r.ErrorIs(err, signingkeys.ErrUnknownKey)

	// Rotating one type leaves the other's active key alone.
	rotated, err := set.Rotate(ctx, models.SigningKeyTypeSession)
	r.NoError(err)
	r.Len(rotated, 1)
	r.Equal(string(models.SigningKeyTypeSession), rotated[0].Type)

	stillLink, err := set.Link.Active(ctx)
	r.NoError(err)
	r.Equal(link.KID, stillLink.KID)

	_, err = set.Rotate(ctx, "bogus")
	r.ErrorIs(err, signingring.ErrUnknownType)

	both, err := set.Rotate(ctx)
	r.NoError(err)
	r.Len(both, 2)
}

// TestSetRetentionPerType: a retired session key goes after the session
// retention, a retired link key stays for the link retention.
func TestSetRetentionPerType(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	set, clock := newSet(t)

	r.NoError(set.Bootstrap(ctx, ""))

	session, err := set.Session.Active(ctx)
	r.NoError(err)

	link, err := set.Link.Active(ctx)
	r.NoError(err)

	_, err = set.Rotate(ctx)
	r.NoError(err)

	clock.Advance(sessionRetention + time.Minute)

	_, err = set.Session.Lookup(ctx, session.KID)
	r.ErrorIs(err, signingkeys.ErrUnknownKey, "a retired session key stops verifying after the session retention")

	_, err = set.Link.Lookup(ctx, link.KID)
	r.NoError(err, "a retired link key keeps verifying")

	rotatedTypes, deleted, err := set.Maintain(ctx, 0)
	r.NoError(err)
	r.Empty(rotatedTypes)
	r.Equal(1, deleted, "only the expired session key is deleted")

	clock.Advance(retention)

	_, deleted, err = set.Maintain(ctx, 0)
	r.NoError(err)
	r.Equal(1, deleted)
}

// TestSetImportsLegacyInBothRings: the pre-ring secret signed sessions and links,
// so both rings import it, each with its own retention.
func TestSetImportsLegacyInBothRings(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	set, clock := newSet(t)

	r.NoError(set.Bootstrap(ctx, "legacy-secret"))

	for _, ring := range set.Rings() {
		key, err := ring.Lookup(ctx, "")
		r.NoError(err, ring.Type())
		r.Equal([]byte("legacy-secret"), key.Secret)
	}

	infos, err := set.List(ctx)
	r.NoError(err)

	imported := map[string]*time.Time{}

	for _, info := range infos {
		if info.Source != nil && *info.Source == models.SigningKeySourceImportedEnv {
			imported[info.Type] = info.VerifyUntil
		}
	}

	r.Len(imported, 2)
	r.WithinDuration(clock.Now().Add(sessionRetention), *imported["session"], time.Second)
	r.WithinDuration(clock.Now().Add(signingring.LegacyRetention), *imported["link"], time.Second)
}

// TestSetRevokeFindsTheRing: a kid is revoked in whichever ring holds it.
func TestSetRevokeFindsTheRing(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()
	set, _ := newSet(t)

	r.NoError(set.Bootstrap(ctx, ""))

	link, err := set.Link.Active(ctx)
	r.NoError(err)

	session, err := set.Session.Active(ctx)
	r.NoError(err)

	keyType, err := set.Revoke(ctx, link.KID)
	r.NoError(err)
	r.Equal(models.SigningKeyTypeLink, keyType)

	newLink, err := set.Link.Active(ctx)
	r.NoError(err)
	r.NotEqual(link.KID, newLink.KID)

	stillSession, err := set.Session.Active(ctx)
	r.NoError(err)
	r.Equal(session.KID, stillSession.KID)

	_, err = set.Revoke(ctx, "ghost")
	r.ErrorIs(err, signingring.ErrKeyNotFound)

	_, err = set.Ring("bogus")
	r.ErrorIs(err, signingring.ErrUnknownType)
}
