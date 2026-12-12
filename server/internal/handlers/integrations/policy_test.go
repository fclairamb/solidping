package integrations_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
)

// The integration policy refuses create, update and test of a forbidden type,
// marks it in the listing, and leaves list and delete working (spec
// 2026-12-12-06 §4).
func TestIntegrationPolicy(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("policy-test", "Policy Test Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	cfg := &config.Config{}
	cfg.EnableLivePolicy()

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	svc := integrations.NewService(dbSvc, creds, nil, cfg)

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "webhook", Name: "Hook", Settings: map[string]any{"url": "https://hooks.acme.com/x"},
	})
	r.NoError(err)

	cfg.PublishPolicy(&config.PolicySnapshot{IntegrationsDisabled: []string{"webhook"}})

	_, err = svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "webhook", Name: "Hook 2", Settings: map[string]any{"url": "https://hooks.acme.com/y"},
	})
	r.ErrorIs(err, integrations.ErrIntegrationTypeDisabled)

	newName := "Renamed"
	_, err = svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{Name: &newName})
	r.ErrorIs(err, integrations.ErrIntegrationTypeDisabled)

	_, err = svc.TestIntegration(ctx, org.Slug, created.UID)
	r.ErrorIs(err, integrations.ErrIntegrationTypeDisabled)

	list, err := svc.ListIntegrations(ctx, org.Slug, nil)
	r.NoError(err)
	r.Len(list.Data, 1)
	r.Equal("server", list.Data[0].DisabledReason)

	// An allowlist forbids everything else too.
	cfg.PublishPolicy(&config.PolicySnapshot{IntegrationsEnabled: []string{"email"}})
	_, err = svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{Name: &newName})
	r.ErrorIs(err, integrations.ErrIntegrationTypeDisabled)

	// Back to allowed: everything works again, no mark in the listing.
	cfg.PublishPolicy(&config.PolicySnapshot{})
	_, err = svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{Name: &newName})
	r.NoError(err)

	list, err = svc.ListIntegrations(ctx, org.Slug, nil)
	r.NoError(err)
	r.Empty(list.Data[0].DisabledReason)
}

// The detail view carries the "server" mark of a forbidden type.
func TestIntegrationPolicyDetailMark(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("policy-detail", "Policy Detail Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	cfg := &config.Config{}
	cfg.EnableLivePolicy()

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	svc := integrations.NewService(dbSvc, creds, nil, cfg)

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "webhook", Name: "Hook", Settings: map[string]any{"url": "https://hooks.acme.com/x"},
	})
	r.NoError(err)

	got, err := svc.GetIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.Empty(got.DisabledReason)

	cfg.PublishPolicy(&config.PolicySnapshot{IntegrationsDisabled: []string{"webhook"}})

	got, err = svc.GetIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.Equal("server", got.DisabledReason)
}
