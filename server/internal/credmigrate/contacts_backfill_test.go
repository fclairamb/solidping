package credmigrate_test

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/credmigrate"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
)

// seedPlainContact inserts a pre-fix contact row: the credential sits in the
// public value column, value_private is NULL.
func seedPlainContact(
	t *testing.T, dbSvc *sqlite.Service, org *models.Organization,
	contactType, value string,
) *models.UserContact {
	t.Helper()

	return seedNamedPlainContact(t, dbSvc, org, contactType+"-backfill", contactType, value)
}

// seedNamedPlainContact is seedPlainContact with a distinct user id, for
// callers that seed several contacts of the same type.
func seedNamedPlainContact(
	t *testing.T, dbSvc *sqlite.Service, org *models.Organization,
	userID, contactType, value string,
) *models.UserContact {
	t.Helper()

	user := models.NewUser(userID + "@example.com")
	require.NoError(t, dbSvc.CreateUser(t.Context(), user))

	contact := models.NewUserContact(user.UID, org.UID, contactType, value, "backfill")
	require.NoError(t, dbSvc.UpsertUserContact(t.Context(), contact))

	return contact
}

func TestContactsBackfillEncrypted(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(newKEK(t), newMemDEKStore())
	r.NoError(err)

	org := models.NewOrganization("contact-backfill", "Contact Backfill")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	const auth = "webpush-auth-secret"
	webpush := seedPlainContact(t, dbSvc, org, models.UserContactTypeWebPush,
		`{"endpoint":"https://fcm.googleapis.com/sub","keys":{"p256dh":"p","auth":"`+auth+`"}}`)
	pushover := seedPlainContact(t, dbSvc, org, models.UserContactTypePushover,
		"uQiRzpo4DXghDmr9QzzfQu27cmVRsG")
	email := seedPlainContact(t, dbSvc, org, models.UserContactTypeEmail, "user@example.com")

	stats, err := credmigrate.Run(ctx, dbSvc, creds, credmigrate.Options{Logger: slog.New(slog.DiscardHandler)})
	r.NoError(err)
	r.Equal(2, stats.ContactsScanned, "email is not a secret-bearing type")
	r.Equal(2, stats.ContactsMigrated)

	// Web push: public value keeps the endpoint, auth is sealed under the key.
	got, err := dbSvc.GetUserContact(ctx, webpush.UID)
	r.NoError(err)
	r.NotContains(got.Value, auth)
	r.NotNil(got.ValuePrivate)
	r.True(credentials.RequiresKey(*got.ValuePrivate))

	value, err := credentials.OpenContactValue(ctx, creds, got)
	r.NoError(err)
	r.Contains(value, auth)

	// Pushover: public value is the 8-rune hint, the key is sealed.
	got, err = dbSvc.GetUserContact(ctx, pushover.UID)
	r.NoError(err)
	r.Equal("uQiRzpo4…", got.Value)
	r.NotNil(got.ValuePrivate)
	r.True(credentials.RequiresKey(*got.ValuePrivate))

	value, err = credentials.OpenContactValue(ctx, creds, got)
	r.NoError(err)
	r.Equal("uQiRzpo4DXghDmr9QzzfQu27cmVRsG", value)

	// Email row is untouched.
	got, err = dbSvc.GetUserContact(ctx, email.UID)
	r.NoError(err)
	r.Equal("user@example.com", got.Value)
	r.Nil(got.ValuePrivate)

	// Idempotent: a second run is a no-op.
	stats, err = credmigrate.Run(ctx, dbSvc, creds, credmigrate.Options{Logger: slog.New(slog.DiscardHandler)})
	r.NoError(err)
	r.Zero(stats.ContactsMigrated)
}

func TestContactsBackfillPlaintextKeyless(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("contact-plain", "Contact Backfill Plain")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	const key = "vQiRzpo4DXghDmr9QzzfQu27cmVRsG"
	pushover := seedPlainContact(t, dbSvc, org, models.UserContactTypePushover, key)

	stats, err := credmigrate.RunPlaintext(ctx, dbSvc, credmigrate.Options{Logger: slog.New(slog.DiscardHandler)})
	r.NoError(err)
	r.Equal(1, stats.ContactsScanned)
	r.Equal(1, stats.ContactsMigrated)

	got, err := dbSvc.GetUserContact(ctx, pushover.UID)
	r.NoError(err)
	r.Equal("vQiRzpo4…", got.Value)
	r.NotNil(got.ValuePrivate)
	r.False(credentials.RequiresKey(*got.ValuePrivate), "keyless mode writes a plaintext envelope")

	value, err := credentials.OpenContactValue(ctx, nil, got)
	r.NoError(err)
	r.Equal(key, value)

	stats, err = credmigrate.RunPlaintext(ctx, dbSvc, credmigrate.Options{Logger: slog.New(slog.DiscardHandler)})
	r.NoError(err)
	r.Zero(stats.ContactsMigrated)
}

func TestContactsBackfillHintCollisionSkips(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(newKEK(t), newMemDEKStore())
	r.NoError(err)

	org := models.NewOrganization("contact-collision", "Contact Collision")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	// One user, two pushover keys sharing their first 8 runes: both hints
	// would be "abcdefgh…" and the second UPDATE would violate the unique
	// index on (user_uid, organization_uid, type, value).
	user := models.NewUser("collision@example.com")
	r.NoError(dbSvc.CreateUser(ctx, user))

	one := models.NewUserContact(user.UID, org.UID, models.UserContactTypePushover, "abcdefghONE-TAIL", "one")
	r.NoError(dbSvc.UpsertUserContact(ctx, one))
	two := models.NewUserContact(user.UID, org.UID, models.UserContactTypePushover, "abcdefghTWO-TAIL", "two")
	r.NoError(dbSvc.UpsertUserContact(ctx, two))

	stats, err := credmigrate.Run(ctx, dbSvc, creds, credmigrate.Options{Logger: slog.New(slog.DiscardHandler)})
	r.NoError(err, "a hint collision must never be boot-fatal")
	r.Equal(2, stats.ContactsScanned)
	r.Equal(1, stats.ContactsMigrated, "the colliding row is skipped, not migrated")

	// One row got split, the other was skipped and keeps its raw key.
	gotOne, err := dbSvc.GetUserContact(ctx, one.UID)
	r.NoError(err)
	gotTwo, err := dbSvc.GetUserContact(ctx, two.UID)
	r.NoError(err)

	split := []*models.UserContact{gotOne, gotTwo}
	sealedCount := 0
	for _, c := range split {
		if c.ValuePrivate != nil {
			sealedCount++
			r.Equal("abcdefgh…", c.Value)
		} else {
			r.Contains(c.Value, "-TAIL", "the skipped row keeps its unsplit value")
		}
	}
	r.Equal(1, sealedCount, "exactly one of the colliding rows is sealed")
}
