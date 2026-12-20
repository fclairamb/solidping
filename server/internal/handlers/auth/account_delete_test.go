package auth

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// gdprSetup builds the service under test, so the GDPR contracts run on
// SQLite here and on Postgres in gdpr_postgres_test.go.
type gdprSetup func(t *testing.T) (*Service, db.Service, context.Context)

func TestDeleteAccountErasesPersonalData(t *testing.T) {
	t.Parallel()
	testDeleteAccountErasesPersonalData(t, setupAuthTestService)
}

func TestDeleteAccountRefusesSoleOwner(t *testing.T) {
	t.Parallel()
	testDeleteAccountRefusesSoleOwner(t, setupAuthTestService)
}

// testDeleteAccountErasesPersonalData: a member (not an owner) deletes their
// account. Their contacts, identity links, tokens and memberships go, the
// address no longer resolves to an account and can sign up again.
func testDeleteAccountErasesPersonalData(t *testing.T, setup gdprSetup) {
	t.Helper()

	r := require.New(t)
	svc, dbService, ctx := setup(t)
	seeded := seedDeletableOrg(ctx, t, dbService, "acme-gdpr")

	user := models.NewUser("alice@acme.com")
	r.NoError(dbService.CreateUser(ctx, user))

	now := time.Now()
	member := models.NewOrganizationMember(seeded.org.UID, user.UID, models.MemberRoleUser)
	member.JoinedAt = &now
	r.NoError(dbService.CreateOrganizationMember(ctx, member))

	contact := models.NewUserContact(user.UID, seeded.org.UID, "sms", "+33600000000", "phone")
	r.NoError(dbService.UpsertUserContact(ctx, contact))
	r.NoError(dbService.EnsureUserNotificationRoute(ctx, user.UID, seeded.org.UID, contact.UID))
	r.NoError(dbService.CreateUserProvider(ctx, models.NewUserProvider(user.UID, models.ProviderTypeGitHub, "4242")))
	r.NoError(dbService.CreateUserToken(ctx,
		models.NewUserToken(user.UID, &seeded.org.UID, "refresh-alice", models.TokenTypeRefresh)))

	// Positive control: the export sees all of it.
	export, err := svc.ExportAccount(ctx, user.UID)
	r.NoError(err)
	r.Equal("alice@acme.com", export.Profile.Email)
	r.Len(export.Organizations, 1)
	r.Len(export.Contacts, 1)
	r.Equal("+33600000000", export.Contacts[0].Value)
	r.Len(export.Identities, 1)
	r.Len(export.Tokens, 1)

	err = svc.DeleteAccount(ctx, user.UID, DeleteAccountRequest{Email: "wrong@acme.com"})
	r.ErrorIs(err, ErrAccountEmailConfirmationMismatch)

	r.NoError(svc.DeleteAccount(ctx, user.UID, DeleteAccountRequest{Email: "Alice@acme.com"}))

	_, err = dbService.GetUserByEmail(ctx, "alice@acme.com")
	r.Error(err)

	contacts, err := dbService.ListUserContactsByTypeValue(ctx, "sms", "+33600000000")
	r.NoError(err)
	r.Empty(contacts)

	providers, err := dbService.ListUserProvidersByUser(ctx, user.UID)
	r.NoError(err)
	r.Empty(providers)

	tokens, err := dbService.ListUserTokens(ctx, user.UID)
	r.NoError(err)
	r.Empty(tokens)

	memberships, err := dbService.ListMembersByUser(ctx, user.UID)
	r.NoError(err)
	r.Empty(memberships)

	// The owner of the org is untouched.
	_, err = dbService.GetUserByEmail(ctx, seeded.owner.Email)
	r.NoError(err)

	// The address is free again.
	r.NoError(dbService.CreateUser(ctx, models.NewUser("alice@acme.com")))
}

// testDeleteAccountRefusesSoleOwner: the only owner of an organization must
// delete it or hand it over first.
func testDeleteAccountRefusesSoleOwner(t *testing.T, setup gdprSetup) {
	t.Helper()

	r := require.New(t)
	svc, dbService, ctx := setup(t)
	seeded := seedDeletableOrg(ctx, t, dbService, "acme-owner")

	err := svc.DeleteAccount(ctx, seeded.owner.UID, DeleteAccountRequest{Email: seeded.owner.Email})
	r.ErrorIs(err, ErrSoleOwner)

	var soleOwner *SoleOwnerError
	r.ErrorAs(err, &soleOwner)
	r.Equal([]string{"acme-owner"}, soleOwner.OrgSlugs)

	_, err = dbService.GetUserByEmail(ctx, seeded.owner.Email)
	r.NoError(err, "a refused deletion changes nothing")

	// A second owner unblocks it.
	other := models.NewUser("bob@acme.com")
	r.NoError(dbService.CreateUser(ctx, other))
	r.NoError(dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(seeded.org.UID, other.UID, models.MemberRoleOwner)))

	r.NoError(svc.DeleteAccount(ctx, seeded.owner.UID, DeleteAccountRequest{Email: seeded.owner.Email}))
}
