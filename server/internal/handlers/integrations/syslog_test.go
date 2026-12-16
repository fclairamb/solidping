package integrations_test

import (
	"bufio"
	"crypto/tls"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

func (e *streamEnv) createSyslog(t *testing.T, body map[string]any) map[string]any {
	t.Helper()

	body["type"] = "syslog"
	if body["name"] == nil {
		body["name"] = "siem"
	}

	rec := e.do(t, "admin", http.MethodPost, "", body)
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())

	return decode(t, rec)
}

// syslogLines starts a newline-framed TLS or TCP receiver and returns its
// port and the lines it read.
func syslogLines(t *testing.T, cfg *tls.Config) (int, <-chan string) {
	t.Helper()

	var (
		ln  net.Listener
		err error
	)

	if cfg != nil {
		ln, err = tls.Listen("tcp", "127.0.0.1:0", cfg)
	} else {
		ln, err = (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	}

	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	lines := make(chan string, 16)

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}

			go func() {
				defer func() { _ = conn.Close() }()

				scanner := bufio.NewScanner(conn)
				for scanner.Scan() {
					lines <- scanner.Text()
				}
			}()
		}
	}()

	addr, ok := ln.Addr().(*net.TCPAddr)
	require.True(t, ok)

	return addr.Port, lines
}

func TestSyslogCreateStreamsByDefaultAndIsNeverADefault(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)

	created := env.createSyslog(t, map[string]any{"settings": map[string]any{"host": "siem.acme.test"}})
	uid, _ := created["uid"].(string)

	stream, _ := created["auditStream"].(map[string]any)
	must.NotNil(stream, "a syslog integration streams from its creation")
	must.Equal(true, stream["enabled"])
	must.ElementsMatch(models.DefaultAuditStreamCategories(), toStrings(stream["categories"]))
	must.True(env.stream(t, uid).Enabled)

	off := env.createSyslog(t, map[string]any{
		"name": "off", "settings": map[string]any{"host": "siem.acme.test"},
		"auditStream": map[string]any{"enabled": false},
	})
	offUID, _ := off["uid"].(string)

	if row := env.stream(t, offUID); row != nil {
		must.False(row.Enabled)
	}

	rec := env.do(t, "admin", http.MethodPost, "", map[string]any{
		"type": "syslog", "name": "d", "isDefault": true, "settings": map[string]any{"host": "siem.acme.test"},
	})
	must.Equal(http.StatusBadRequest, rec.Code, rec.Body.String())
	must.Contains(rec.Body.String(), "cannot notify")

	_, err := env.svc.TestIntegration(t.Context(), env.org.Slug, uid)
	must.ErrorIs(err, integrations.ErrIntegrationNotNotifiable)
}

func TestSyslogSettingsValidation(t *testing.T) {
	t.Parallel()

	env := newStreamEnv(t)
	ca := testsupport.NewTestCA(t)
	cert, key := ca.Issue(t, &testsupport.CertOptions{CommonName: "solidping", Client: true})
	_, otherKey := ca.Issue(t, &testsupport.CertOptions{CommonName: "other", Client: true})
	expired, expiredKey := ca.Issue(t, &testsupport.CertOptions{
		CommonName: "old", Client: true, NotAfter: time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC),
	})

	refused := map[string]struct {
		settings map[string]any
		field    string
	}{
		"no host":  {map[string]any{}, "host"},
		"udp":      {map[string]any{"host": "h.acme.test", "transport": "udp"}, "transport"},
		"bad port": {map[string]any{"host": "h.acme.test", "port": 70000}, "port"},
		"tcp with TLS field": {
			map[string]any{"host": "h.acme.test", "transport": "tcp", "caCertificate": ca.PEM()},
			"caCertificate",
		},
		"bad CA":           {map[string]any{"host": "h.acme.test", "caCertificate": "nope"}, "caCertificate"},
		"key without cert": {map[string]any{"host": "h.acme.test", "clientKey": key}, "clientCertificate"},
		"cert without key": {map[string]any{"host": "h.acme.test", "clientCertificate": cert}, "clientKey"},
		"mismatched key": {
			map[string]any{"host": "h.acme.test", "clientCertificate": cert, "clientKey": otherKey},
			"clientKey",
		},
		"expired": {
			map[string]any{"host": "h.acme.test", "clientCertificate": expired, "clientKey": expiredKey},
			"expired on 2026-03-04",
		},
		"framing":  {map[string]any{"host": "h.acme.test", "framing": "cr"}, "framing"},
		"facility": {map[string]any{"host": "h.acme.test", "facility": 24}, "facility"},
		"app name": {map[string]any{"host": "h.acme.test", "appName": strings.Repeat("a", 49)}, "appName"},
		"hostname": {map[string]any{"host": "h.acme.test", "hostname": "a b"}, "hostname"},
		"skip verify": {
			map[string]any{"host": "h.acme.test", "transport": "tcp", "serverName": "x"},
			"serverName",
		},
	}

	for name, tc := range refused {
		rec := env.do(t, "admin", http.MethodPost, "", map[string]any{
			"type": "syslog", "name": "s", "settings": tc.settings,
		})
		require.Equal(t, http.StatusBadRequest, rec.Code, "%s: %s", name, rec.Body.String())
		require.Contains(t, rec.Body.String(), "VALIDATION_ERROR", name)
		require.Contains(t, rec.Body.String(), tc.field, name)
		require.NotContains(t, rec.Body.String(), "PRIVATE KEY", name)
	}

	created := env.createSyslog(t, map[string]any{"settings": map[string]any{
		"host": "h.acme.test", "transport": "tcp", "port": 1514, "framing": "newline", "facility": "local3",
	}})
	uid, _ := created["uid"].(string)

	rec := env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": map[string]any{
		"host": "h.acme.test", "transport": "tcp", "caCertificate": ca.PEM(),
	}})
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())

	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": map[string]any{
		"host": "h.acme.test", "transport": "tls", "caCertificate": ca.PEM(),
	}})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestSyslogClientKeyIsSealedAndTheTestEventUsesIt(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)
	ctx := t.Context()

	ca := testsupport.NewTestCA(t)
	cert, key := ca.Issue(t, &testsupport.CertOptions{CommonName: "solidping", Client: true})
	port, lines := syslogLines(t, &tls.Config{
		Certificates: []tls.Certificate{ca.ServerTLS(t)}, MinVersion: tls.VersionTLS12,
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.Pool(),
	})

	created := env.createSyslog(t, map[string]any{"settings": map[string]any{
		"host": "127.0.0.1", "port": port, "caCertificate": ca.PEM(), "framing": "newline",
		"clientCertificate": cert, "clientKey": key, "hostname": "sp.acme.test",
	}})
	must.Contains(created["settingsPrivateKeys"], "clientKey")

	uid, _ := created["uid"].(string)
	must.NotContains(created["settings"], "clientKey")

	stored, err := env.db.GetChannel(ctx, uid)
	must.NoError(err)
	must.NotContains(stored.Settings, "clientKey", "sealed, never in the public settings")

	rec := env.do(t, "user", http.MethodGet, "/"+uid, nil)
	must.NotContains(rec.Body.String(), "PRIVATE KEY")

	// A PATCH without the key keeps the stored one (the certificate still
	// has its key, or the merge would be refused).
	rec = env.do(t, "admin", http.MethodPatch, "/"+uid, map[string]any{"settings": map[string]any{
		"host": "127.0.0.1", "port": port, "caCertificate": ca.PEM(), "framing": "newline",
		"clientCertificate": cert, "appName": "acme-audit", "hostname": "sp.acme.test",
	}})
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())
	must.NotContains(rec.Body.String(), "PRIVATE KEY")

	// The test event dials a fresh mutual-TLS connection with the sealed key.
	rec = env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/test", nil)
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())
	must.Equal(true, decode(t, rec)["success"], rec.Body.String())

	select {
	case line := <-lines:
		must.True(strings.HasPrefix(line, "<109>1 "), line)
		must.Contains(line, " sp.acme.test acme-audit - integration.audit_stream.test - {")
	case <-time.After(5 * time.Second):
		t.Fatal("the receiver got no test event")
	}
}

func TestSyslogTestEventReportsTheTLSError(t *testing.T) {
	t.Parallel()

	must := require.New(t)
	env := newStreamEnv(t)

	ca := testsupport.NewTestCA(t)
	port, _ := syslogLines(t, &tls.Config{Certificates: []tls.Certificate{ca.ServerTLS(t)}, MinVersion: tls.VersionTLS12})

	created := env.createSyslog(t, map[string]any{"settings": map[string]any{
		"host": "127.0.0.1", "port": port, "caCertificate": testsupport.NewTestCA(t).PEM(),
	}})
	uid, _ := created["uid"].(string)

	rec := env.do(t, "admin", http.MethodPost, "/"+uid+"/audit-stream/test", nil)
	must.Equal(http.StatusOK, rec.Code, rec.Body.String())

	result := decode(t, rec)
	must.Equal(false, result["success"])
	must.Contains(result["error"], "x509: certificate signed by unknown authority")
}

func TestSyslogOperatorPolicy(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("syslog-policy", "Syslog Policy")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	cfg := &config.Config{}
	cfg.EnableLivePolicy()
	cfg.PublishPolicy(&config.PolicySnapshot{IntegrationsDisabled: []string{"syslog"}})

	creds, err := credentials.NewService(nil, nil)
	r.NoError(err)

	svc := integrations.NewService(dbSvc, creds, nil, cfg)

	_, err = svc.CreateIntegration(ctx, org.Slug, integrations.CreateIntegrationRequest{
		Type: "syslog", Name: "s", Settings: map[string]any{"host": "siem.acme.com"},
	})
	r.ErrorIs(err, integrations.ErrIntegrationTypeDisabled)
}
