package datakey

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

func newKey(t *testing.T) []byte {
	t.Helper()

	key := make([]byte, 32)
	_, err := io.ReadFull(rand.Reader, key)
	require.NoError(t, err)

	return key
}

func newSQLite(t *testing.T) db.Service {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

func newPostgres(t *testing.T) db.Service {
	t.Helper()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: testsupport.FreePort(t)})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	require.NoError(t, dbSvc.Initialize(t.Context()))
	t.Cleanup(func() { _ = dbSvc.Close() })

	return dbSvc
}

// world is a database holding one sealed value of every kind, for two orgs and the system.
type world struct {
	db     db.Service
	ring   *credentials.KeyRing
	svc    credentials.Service
	sealer *credentials.SystemSealer
	orgs   []*models.Organization
}

func (w *world) exec(ctx context.Context, t *testing.T, query string, args ...any) {
	t.Helper()

	_, err := w.db.DB().ExecContext(ctx, query, args...)
	require.NoError(t, err, query)
}

func (w *world) orgEnvelope(ctx context.Context, t *testing.T, org *models.Organization, kind string) string {
	t.Helper()

	envelope, err := w.svc.EncryptForOrg(ctx, org.UID, map[string]any{"secret": kind + "/" + org.Slug})
	require.NoError(t, err)

	return envelope
}

func (w *world) systemEnvelope(ctx context.Context, t *testing.T, kind string) string {
	t.Helper()

	envelope, err := w.sealer.Seal(ctx, map[string]any{"secret": kind})
	require.NoError(t, err)

	return envelope
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()

	raw, err := json.Marshal(value)
	require.NoError(t, err)

	return string(raw)
}

func marker(t *testing.T, envelope string) string {
	t.Helper()

	return mustJSON(t, map[string]string{"$sp_sealed": envelope})
}

// newWorld seeds every sealed location under key.
func newWorld(ctx context.Context, t *testing.T, dbSvc db.Service, key []byte) *world {
	t.Helper()
	r := require.New(t)

	ring, err := credentials.NewKeyRing(key)
	r.NoError(err)

	w := &world{
		db: dbSvc, ring: ring,
		svc:    credentials.NewServiceWithRing(ring, credentials.NewParamStore(dbSvc)),
		sealer: credentials.NewSystemSealerWithRing(ring, dbSvc),
	}

	for _, slug := range []string{"acme", "globex"} {
		org := models.NewOrganization(slug, "")
		r.NoError(dbSvc.CreateOrganization(ctx, org))
		w.orgs = append(w.orgs, org)

		w.seedOrg(ctx, t, org)
	}

	w.seedSystem(ctx, t)

	return w
}

func (w *world) seedOrg(ctx context.Context, t *testing.T, org *models.Organization) {
	t.Helper()

	checkUID := uuid.New().String()
	w.exec(ctx, t, "INSERT INTO checks (uid, organization_uid, type, config_private)"+
		" VALUES (?, ?, 'http', ?)",
		checkUID, org.UID, w.orgEnvelope(ctx, t, org, "checks.config_private"))
	w.exec(ctx, t, "INSERT INTO check_jobs (uid, organization_uid, check_uid, period, config_private)"+
		" VALUES (?, ?, ?, '00:01:00', ?)",
		uuid.New().String(), org.UID, checkUID, w.orgEnvelope(ctx, t, org, "check_jobs.config_private"))
	w.exec(ctx, t, "INSERT INTO integrations (uid, organization_uid, type, name, settings_private)"+
		" VALUES (?, ?, 'webhook', 'hook', ?)",
		uuid.New().String(), org.UID, w.orgEnvelope(ctx, t, org, "integrations.settings_private"))
	w.exec(ctx, t, "INSERT INTO organization_providers (uid, organization_uid, provider_type, provider_id,"+
		" metadata_private)"+
		" VALUES (?, ?, 'slack', ?, ?)",
		uuid.New().String(), org.UID, "T"+org.Slug,
		w.orgEnvelope(ctx, t, org, "organization_providers.metadata_private"))

	pageUID := uuid.New().String()
	w.exec(ctx, t, "INSERT INTO status_pages (uid, organization_uid, name, slug) VALUES (?, ?, 'Status', ?)",
		pageUID, org.UID, "status-"+org.Slug)
	w.exec(ctx, t, "INSERT INTO status_page_subscriber (uid, organization_uid, status_page_uid, confirm_token,"+
		" unsubscribe_token, scope, endpoint_private) VALUES (?, ?, ?, ?, ?, 'page', ?)",
		uuid.New().String(), org.UID, pageUID, uuid.New().String(), uuid.New().String(),
		w.orgEnvelope(ctx, t, org, "status_page_subscriber.endpoint_private"))

	// A secret-bearing user contact: the startup write path stores the
	// credential (keys.auth) in value_private, the public hint in value.
	contactUserUID := uuid.New().String()
	w.exec(ctx, t, "INSERT INTO users (uid, email) VALUES (?, ?)",
		contactUserUID, "contact-"+org.Slug+"@acme.test")
	w.exec(ctx, t, "INSERT INTO user_contacts (uid, user_uid, organization_uid, type, value, value_private, label)"+
		" VALUES (?, ?, ?, 'webpush', ?, ?, 'wp')",
		uuid.New().String(), contactUserUID, org.UID,
		"{\"endpoint\":\"https://push.example/\"+org.Slug+\"\"}",
		w.orgEnvelope(ctx, t, org, "user_contacts.value_private"))

	jobConfig := mustJSON(t, map[string]any{
		"template": "invite", "sealedTemplateData": w.orgEnvelope(ctx, t, org, "jobs.config"),
	})
	w.exec(ctx, t, "INSERT INTO jobs (uid, organization_uid, type, config) VALUES (?, ?, 'email', ?)",
		uuid.New().String(), org.UID, jobConfig)
}

func (w *world) seedSystem(ctx context.Context, t *testing.T) {
	t.Helper()

	w.exec(ctx, t, "INSERT INTO parameters (uid, key, value, secret) VALUES (?, 'smtp.password', ?, true)",
		uuid.New().String(), `{"value":`+marker(t, w.systemEnvelope(ctx, t, "parameters.value"))+`}`)
	w.exec(ctx, t, "INSERT INTO app_settings (key, value) VALUES ('saml.sp_private_key_pem', ?)",
		marker(t, w.systemEnvelope(ctx, t, "app_settings.value")))
	w.exec(ctx, t, "INSERT INTO signing_keys (kid, type, secret) VALUES ('k1', 'session', ?)",
		marker(t, w.systemEnvelope(ctx, t, "signing_keys.secret")))
	w.exec(ctx, t, "INSERT INTO users (uid, email, totp_secret) VALUES (?, 'a@acme.test', ?)",
		uuid.New().String(), w.systemEnvelope(ctx, t, "users.totp_secret"))
	w.exec(ctx, t, "INSERT INTO device_auth_requests (uid, device_code, user_code, client_name, expires_at, token_value)"+
		" VALUES (?, 'dc', 'uc', 'cli', '2099-01-01 00:00:00', ?)",
		uuid.New().String(), w.systemEnvelope(ctx, t, "device_auth_requests.token_value"))
	w.exec(ctx, t, "INSERT INTO tls_storage (key, value, modified_at) VALUES ('acme/cert', ?, CURRENT_TIMESTAMP)",
		[]byte("$sp_tls_sealed:"+w.systemEnvelope(ctx, t, "tls_storage.value")))
	w.exec(ctx, t, "INSERT INTO tls_storage (key, value, modified_at) VALUES ('acme/plain', ?, CURRENT_TIMESTAMP)",
		[]byte("-----BEGIN CERTIFICATE-----"))
	// A system job (no organization) seals under the system key.
	jobConfig := mustJSON(t, map[string]any{"sealedTemplateData": w.systemEnvelope(ctx, t, "jobs.config")})
	w.exec(ctx, t, "INSERT INTO jobs (uid, type, config) VALUES (?, 'email', ?)", uuid.New().String(), jobConfig)
}
