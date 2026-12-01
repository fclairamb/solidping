package integrations_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
)

func TestCreateIntegration_RejectsChatWebhookURLOnGenericWebhook(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"discord": "https://discord.com/api/webhooks/123/acme-token",
		"slack":   "https://hooks.slack.com/services/T000/B000/acme",
		"teams":   "https://acme.webhook.office.com/webhookb2/acme",
	}

	for name, rawURL := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			svc, org, ctx := newGuardedSenderURLSvc(t, egress.New(false))

			_, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
				Type: "webhook", Name: "hook", Settings: map[string]any{"url": rawURL},
			})
			r.ErrorIs(err, integrations.ErrInvalidSettings)

			list, listErr := svc.ListIntegrations(ctx, org.Slug, nil)
			r.NoError(listErr)
			r.Empty(list.Data)
		})
	}
}

func TestUpdateIntegration_ChatWebhookURLOnlyCheckedWhenURLChanges(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, org, ctx := newGuardedSenderURLSvc(t, egress.New(false))

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "webhook", Name: "hook", Settings: map[string]any{"url": "https://example.com/hook"},
	})
	r.NoError(err)

	_, err = svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{
		Settings: map[string]any{"url": "https://discord.com/api/webhooks/123/acme-token"},
	})
	r.ErrorIs(err, integrations.ErrInvalidSettings)

	name := "renamed"
	_, err = svc.UpdateIntegration(ctx, org.Slug, created.UID, integrations.UpdateIntegrationRequest{Name: &name})
	r.NoError(err)
}

func TestIntegration_LastDeliveryError(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(newKEK(t), newMemDEKStore())
	r.NoError(err)

	org := models.NewOrganization("lde"+sanitizeSlug(t.Name()), "Last Delivery Org")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc := integrations.NewService(dbSvc, creds, &services.Registry{EgressGuard: egress.New(false)}, &config.Config{})

	created, err := svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "webhook", Name: "hook", Settings: map[string]any{"url": "https://example.com/hook"},
	})
	r.NoError(err)

	got, err := svc.GetIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.Nil(got.LastDeliveryError)

	chk := models.NewCheck(org.UID, "lde-check", "http")
	r.NoError(dbSvc.CreateCheck(ctx, chk))

	inc := models.NewIncident(org.UID, chk.UID, time.Now(), "acme down")
	r.NoError(dbSvc.CreateIncident(ctx, inc))

	now := time.Now()
	mk := func(status string, at time.Time) {
		n := &models.IncidentNotification{
			UID: "n-" + status + at.Format("150405.000000"), OrganizationUID: org.UID, IncidentUID: inc.UID,
			EventType: "incident.escalated", Source: models.IncidentNotificationSourceCheckConnection,
			ConnectionUID: &created.UID, ChannelType: "webhook", Status: status, CreatedAt: at,
		}
		if status == models.IncidentNotificationStatusFailed {
			msg := "400 Cannot send an empty message"
			n.Error = &msg
			n.DeliveryDetails = &models.DeliveryDetails{HTTPStatusCode: 400}
		}

		r.NoError(dbSvc.CreateIncidentNotification(ctx, n))
	}

	mk(models.IncidentNotificationStatusFailed, now.Add(-2*time.Minute))
	got, err = svc.GetIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.NotNil(got.LastDeliveryError)
	r.Equal(400, got.LastDeliveryError.HTTPStatusCode)
	r.Equal("incident.escalated", got.LastDeliveryError.EventType)

	list, err := svc.ListIntegrations(ctx, org.Slug, nil)
	r.NoError(err)
	r.NotNil(list.Data[0].LastDeliveryError)

	mk(models.IncidentNotificationStatusSent, now.Add(-1*time.Minute))
	got, err = svc.GetIntegration(ctx, org.Slug, created.UID)
	r.NoError(err)
	r.Nil(got.LastDeliveryError, "a later success clears the error")
}
