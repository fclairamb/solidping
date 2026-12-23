package middleware

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// TestEvidenceOwnerIsAdmin: an evidence token works while its creator is an
// admin of its organization (spec 2026-12-16-33); a super admin always is, and
// an organization that cannot be found refuses it.
func TestEvidenceOwnerIsAdmin(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbService, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbService.Initialize(ctx))
	t.Cleanup(func() { _ = dbService.Close() })

	cfg := &config.Config{Auth: config.AuthConfig{Keys: signingkeys.Static([]byte("s")), AccessTokenExpiry: time.Hour}}
	m := NewAuthMiddleware(auth.NewService(dbService, cfg.Auth, cfg, nil, nil), dbService, cfg)

	org := models.NewOrganization("acme", "Acme")
	r.NoError(dbService.CreateOrganization(ctx, org))

	admin := models.NewUser("admin@acme.example")
	r.NoError(dbService.CreateUser(ctx, admin))
	r.NoError(dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, admin.UID, models.MemberRoleAdmin)))

	member := models.NewUser("member@acme.example")
	r.NoError(dbService.CreateUser(ctx, member))
	r.NoError(dbService.CreateOrganizationMember(ctx,
		models.NewOrganizationMember(org.UID, member.UID, models.MemberRoleUser)))

	root := &models.User{UID: "root", SuperAdmin: true}
	stranger := models.NewUser("stranger@acme.example")
	r.NoError(dbService.CreateUser(ctx, stranger))

	r.True(m.evidenceOwnerIsAdmin(ctx, admin, "acme"))
	r.True(m.evidenceOwnerIsAdmin(ctx, root, "acme"))
	r.False(m.evidenceOwnerIsAdmin(ctx, member, "acme"))
	r.False(m.evidenceOwnerIsAdmin(ctx, stranger, "acme"))
	r.False(m.evidenceOwnerIsAdmin(ctx, admin, "no-such-org"))
}
