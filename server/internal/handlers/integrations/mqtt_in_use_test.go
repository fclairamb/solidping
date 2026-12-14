package integrations_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// Issue #1410: an MQTT integration that mqtt checks take their broker from
// cannot be deleted; the 409 names those checks.

func newInUseEnv(t *testing.T) (*handlerTestEnv, *sqlite.Service) {
	t.Helper()

	ctx := t.Context()
	r := require.New(t)

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	creds, err := credentials.NewService(newKEK(t), newMemDEKStore())
	r.NoError(err)

	org := models.NewOrganization("integ-in-use", "Integ In Use")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	svc := integrations.NewService(dbSvc, creds, nil, nil)
	handler := integrations.NewHandler(svc, &config.Config{})

	router := httpx.New()
	group := router.NewGroup("/api/v1/orgs/:org/integrations")
	group.DELETE("/:uid", handler.DeleteIntegration)

	return &handlerTestEnv{router: router, svc: svc, org: org}, dbSvc
}

func createMQTTDependent(t *testing.T, dbSvc *sqlite.Service, orgUID, slug, name, connUID string) {
	t.Helper()

	check := models.NewCheck(orgUID, slug, "mqtt")
	if name != "" {
		check.Name = &name
	}

	check.Config = models.JSONMap{"connectionUid": connUID}
	require.NoError(t, dbSvc.CreateCheck(t.Context(), check))
}

func TestDeleteMQTTIntegrationInUseConflicts(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	env, dbSvc := newInUseEnv(t)
	ctx := t.Context()

	used := models.NewIntegration(env.org.UID, models.ConnectionTypeMQTT, "Acme broker")
	used.Settings = models.JSONMap{"broker_url": "mqtt://broker.acme.com"}
	r.NoError(dbSvc.CreateChannel(ctx, used))

	createMQTTDependent(t, dbSvc, env.org.UID, "mqtt-kitchen", "Kitchen sensor", used.UID)
	createMQTTDependent(t, dbSvc, env.org.UID, "mqtt-garage", "", used.UID)
	// A check of another type naming the same UID does not count.
	other := models.NewCheck(env.org.UID, "http-other", "http")
	other.Config = models.JSONMap{"url": "https://acme.com", "connectionUid": used.UID}
	r.NoError(dbSvc.CreateCheck(ctx, other))

	rec := env.do(t, "admin", http.MethodDelete, env.basePath()+"/"+used.UID, nil)
	r.Equal(http.StatusConflict, rec.Code, rec.Body.String())

	var body base.ErrorResponse
	r.NoError(json.Unmarshal(rec.Body.Bytes(), &body))
	r.Equal(string(base.ErrorCodeConflict), body.Code)
	r.Contains(body.Title, "Kitchen sensor")
	r.Contains(body.Title, "mqtt-garage")
	r.NotContains(body.Title, "http-other")

	_, err := dbSvc.GetChannel(ctx, used.UID)
	r.NoError(err, "the integration is still there")

	// Positive control: an integration no check references is deleted.
	free := models.NewIntegration(env.org.UID, models.ConnectionTypeMQTT, "Spare broker")
	free.Settings = models.JSONMap{"broker_url": "mqtt://spare.acme.com"}
	r.NoError(dbSvc.CreateChannel(ctx, free))

	rec = env.do(t, "admin", http.MethodDelete, env.basePath()+"/"+free.UID, nil)
	r.Equal(http.StatusNoContent, rec.Code, rec.Body.String())
}
