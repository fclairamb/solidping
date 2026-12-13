package dbcontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runAccessReviewBatchReads checks the three batch reads behind the access
// review: org-scoped tokens by type, and passkeys and providers by user.
//
//nolint:funlen // one scenario, sequential assertions
func runAccessReviewBatchReads(t *testing.T, fix *fixture) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("access-review-org", "Access Review Org")
	must.NoError(svc.CreateOrganization(ctx, org))

	other := models.NewOrganization("access-review-other", "Access Review Other")
	must.NoError(svc.CreateOrganization(ctx, other))

	user := models.NewUser("access-review@example.test")
	must.NoError(svc.CreateUser(ctx, user))

	mkToken := func(orgUID string, typ models.TokenType, deleted bool) {
		token := models.NewUserToken(user.UID, &orgUID, uuid.NewString(), typ)
		if deleted {
			now := time.Now()
			token.DeletedAt = &now
		}

		must.NoError(svc.CreateUserToken(ctx, token))
	}

	mkToken(org.UID, models.TokenTypePAT, false)
	mkToken(org.UID, models.TokenTypeOAuthRefresh, false)
	mkToken(org.UID, models.TokenTypeRefresh, false)
	mkToken(org.UID, models.TokenTypePAT, true)
	mkToken(other.UID, models.TokenTypePAT, false)

	tokens, err := svc.ListOrgTokensByType(ctx, org.UID,
		[]models.TokenType{models.TokenTypePAT, models.TokenTypeOAuthRefresh})
	must.NoError(err)
	must.Len(tokens, 2)

	none, err := svc.ListOrgTokensByType(ctx, org.UID, nil)
	must.NoError(err)
	must.Empty(none)

	now := time.Now()
	must.NoError(svc.CreateUserPasskey(ctx, &models.UserPasskey{
		UID: uuid.NewString(), UserUID: user.UID, Name: "key", CredentialID: []byte(uuid.NewString()),
		PublicKey: []byte("pk"), CreatedAt: now, UpdatedAt: now,
	}))

	passkeys, err := svc.ListUserPasskeysByUsers(ctx, []string{user.UID})
	must.NoError(err)
	must.Len(passkeys, 1)

	empty, err := svc.ListUserPasskeysByUsers(ctx, nil)
	must.NoError(err)
	must.Empty(empty)

	must.NoError(svc.CreateUserProvider(ctx, models.NewUserProvider(user.UID, models.ProviderTypeGitHub, "gh-1")))

	providers, err := svc.ListUserProvidersByUsers(ctx, []string{user.UID})
	must.NoError(err)
	must.Len(providers, 1)

	noProviders, err := svc.ListUserProvidersByUsers(ctx, nil)
	must.NoError(err)
	must.Empty(noProviders)
}
