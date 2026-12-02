package identitylink_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/identitylink"
)

// addVerifiedDiscordContact adds a `discord` contact as the OAuth link-mode
// round trip creates it: born verified.
func (e *identityEnv) addVerifiedDiscordContact(t *testing.T, userUID, snowflake string) {
	t.Helper()

	r := require.New(t)
	ctx := t.Context()

	contact := models.NewUserContact(userUID, e.org.UID, models.UserContactTypeDiscord, snowflake, "Discord")
	now := time.Now()
	contact.VerifiedAt = &now
	r.NoError(e.db.UpsertUserContact(ctx, contact))
	r.NoError(e.db.EnsureUserNotificationRoute(ctx, userUID, e.org.UID, contact.UID))
}

// TestDiscordUserToMember: only a binding Discord vouched for (a sign-in, or a
// verified contact) maps a Discord user id back to a member (security finding
// BD2). An unverified contact, an admin's hand-typed mapping, another type of
// integration and an ambiguous claim all resolve to nobody.
func TestDiscordUserToMember(t *testing.T) {
	t.Parallel()

	t.Run("sign-in", func(t *testing.T) {
		t.Parallel()

		env := newIdentityEnv(t)
		env.addDiscordSignIn(t, "SNOW-1")

		require.Equal(t, env.user.UID,
			identitylink.DiscordUserToMember(t.Context(), env.db, env.conn, "SNOW-1"))
		require.Empty(t, identitylink.DiscordUserToMember(t.Context(), env.db, env.conn, "SNOW-OTHER"))
	})

	t.Run("verified contact", func(t *testing.T) {
		t.Parallel()

		env := newIdentityEnv(t)
		env.addVerifiedDiscordContact(t, env.user.UID, "SNOW-1")

		require.Equal(t, env.user.UID,
			identitylink.DiscordUserToMember(t.Context(), env.db, env.conn, "SNOW-1"))
	})

	t.Run("unverified contact is not a link", func(t *testing.T) {
		t.Parallel()

		env := newIdentityEnv(t)
		env.addDiscordContact(t, "SNOW-1")

		require.Empty(t, identitylink.DiscordUserToMember(t.Context(), env.db, env.conn, "SNOW-1"))
	})

	t.Run("admin mapping is not a link", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		env := newIdentityEnv(t)
		r.NoError(env.db.UpsertUserIntegrationIdentity(t.Context(), models.NewUserIntegrationIdentity(
			env.org.UID, env.conn.UID, env.user.UID, "SNOW-1", "alice", models.IdentitySourceManual)))

		r.Empty(identitylink.DiscordUserToMember(t.Context(), env.db, env.conn, "SNOW-1"))
	})

	t.Run("two members claiming it is ambiguous", func(t *testing.T) {
		t.Parallel()

		r := require.New(t)
		ctx := t.Context()
		env := newIdentityEnv(t)
		env.addDiscordSignIn(t, "SNOW-1")

		bob := models.NewUser("bob@acme.com")
		r.NoError(env.db.CreateUser(ctx, bob))
		r.NoError(env.db.CreateOrganizationMember(ctx,
			models.NewOrganizationMember(env.org.UID, bob.UID, models.MemberRoleUser)))
		env.addVerifiedDiscordContact(t, bob.UID, "SNOW-1")

		r.Empty(identitylink.DiscordUserToMember(ctx, env.db, env.conn, "SNOW-1"))
	})

	t.Run("nil safe and discord only", func(t *testing.T) {
		t.Parallel()

		env := newIdentityEnv(t)
		env.addDiscordSignIn(t, "SNOW-1")

		slackConn := *env.conn
		slackConn.Type = models.ConnectionTypeSlack

		require.Empty(t, identitylink.DiscordUserToMember(t.Context(), nil, env.conn, "SNOW-1"))
		require.Empty(t, identitylink.DiscordUserToMember(t.Context(), env.db, nil, "SNOW-1"))
		require.Empty(t, identitylink.DiscordUserToMember(t.Context(), env.db, env.conn, ""))
		require.Empty(t, identitylink.DiscordUserToMember(t.Context(), env.db, &slackConn, "SNOW-1"))
	})
}
