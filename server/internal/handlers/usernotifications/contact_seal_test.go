package usernotifications

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// webpushSubJSON builds the subscription payload a browser hands us.
func webpushSubJSON(endpoint, auth string) string {
	return `{"endpoint":"` + endpoint + `","keys":{"p256dh":"BArn6b","auth":"` + auth + `"}}`
}

// TestCreateContact_WebPush_SealsAuth verifies the at-rest split: the value
// column must not carry the subscription's keys.auth — the credential lives in
// value_private as a sealed envelope (a plaintext one here, since the test
// service has no master key), and the API response echoes only the public form.
func TestCreateContact_WebPush_SealsAuth(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	svc, org, user := setupUserNotificationsService(t)

	const auth = "super-secret-auth-key"
	route, err := svc.CreateContact(ctx, org.Slug, user, CreateContactRequest{
		Type:  models.UserContactTypeWebPush,
		Value: webpushSubJSON("https://fcm.googleapis.com/subscribe-1", auth),
		Label: "Chrome",
	})
	r.NoError(err)

	r.NotContains(route.Contact.Value, auth, "the API response never echoes keys.auth")
	r.Contains(route.Contact.Value, "https://fcm.googleapis.com/subscribe-1")
	r.Contains(route.Contact.Value, "p256dh")

	row, err := svc.db.GetUserContact(ctx, route.Contact.UID)
	r.NoError(err)
	r.NotContains(row.Value, auth, "the public column must not carry keys.auth")
	r.NotNil(row.ValuePrivate, "the credential part is sealed")
	r.False(credentials.RequiresKey(*row.ValuePrivate), "keyless mode writes a plaintext envelope")
	r.Contains(*row.ValuePrivate, auth, "the envelope (not the public column) carries the secret")
}

// TestCreateContact_WebPush_DedupsOnPublicValue verifies re-posting the same
// subscription dedups (no second row), because the comparison runs on the
// canonical public value.
func TestCreateContact_WebPush_DedupsOnPublicValue(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	svc, org, user := setupUserNotificationsService(t)

	first, err := svc.CreateContact(ctx, org.Slug, user, CreateContactRequest{
		Type:  models.UserContactTypeWebPush,
		Value: webpushSubJSON("https://fcm.googleapis.com/subscribe-2", "auth-one"),
		Label: "first",
	})
	r.NoError(err)

	again, err := svc.CreateContact(ctx, org.Slug, user, CreateContactRequest{
		Type:  models.UserContactTypeWebPush,
		Value: webpushSubJSON("https://fcm.googleapis.com/subscribe-2", "auth-one"),
		Label: "second",
	})
	r.NoError(err)
	r.Equal(first.Contact.UID, again.Contact.UID, "same subscription, same contact row")

	routes, err := svc.db.ListUserContactsWithRoutes(ctx, user.UID, org.UID)
	r.NoError(err)
	r.Len(routes, 1)
}

// TestCreateContact_WebPush_RotatedAuthUpdatesEnvelope verifies that a
// re-subscribe with a rotated auth key (same endpoint) lands on the upsert's
// conflict branch and REPLACES the stored envelope, instead of leaving the
// dead subscription's secret in place.
func TestCreateContact_WebPush_RotatedAuthUpdatesEnvelope(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := context.Background()

	svc, org, user := setupUserNotificationsService(t)

	const endpoint = "https://fcm.googleapis.com/subscribe-3"

	first, err := svc.CreateContact(ctx, org.Slug, user, CreateContactRequest{
		Type:  models.UserContactTypeWebPush,
		Value: webpushSubJSON(endpoint, "auth-rotation-old"),
		Label: "before rotate",
	})
	r.NoError(err)

	before, err := svc.db.GetUserContact(ctx, first.Contact.UID)
	r.NoError(err)
	r.NotNil(before.ValuePrivate)

	rotated, err := svc.CreateContact(ctx, org.Slug, user, CreateContactRequest{
		Type:  models.UserContactTypeWebPush,
		Value: webpushSubJSON(endpoint, "auth-rotation-NEW"),
		Label: "after rotate",
	})
	r.NoError(err)
	r.Equal(first.Contact.UID, rotated.Contact.UID)

	after, err := svc.db.GetUserContact(ctx, first.Contact.UID)
	r.NoError(err)
	r.NotNil(after.ValuePrivate)
	r.NotEqual(*before.ValuePrivate, *after.ValuePrivate, "the envelope must carry the rotated key")

	value, err := credentials.OpenContactValue(ctx, nil, after)
	r.NoError(err)
	r.Contains(value, "auth-rotation-NEW")
	r.NotContains(value, "auth-rotation-old")
}
