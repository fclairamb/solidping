package auditsystem_test

import (
	"bufio"
	"crypto/tls"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/auditstream/auditsystem"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifications"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// tlsSyslogListener is an in-process RFC 5425 receiver with newline framing
// that records each connection's client certificate.
type tlsSyslogListener struct {
	mu       sync.Mutex
	messages []string
	clients  []string
	server   *tls.Certificate
}

func (l *tlsSyslogListener) setServer(cert tls.Certificate) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.server = &cert
}

func (l *tlsSyslogListener) snapshot() ([]string, []string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]string(nil), l.messages...), append([]string(nil), l.clients...)
}

func startTLSSyslogListener(t *testing.T, server tls.Certificate, clientCA *testsupport.TestCA) (*tlsSyslogListener, int) {
	t.Helper()

	l := &tlsSyslogListener{server: &server}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			l.mu.Lock()
			defer l.mu.Unlock()

			return l.server, nil
		},
		ClientAuth: tls.RequireAndVerifyClientCert,
		ClientCAs:  clientCA.Pool(),
		VerifyConnection: func(state tls.ConnectionState) error {
			l.mu.Lock()
			defer l.mu.Unlock()

			l.clients = append(l.clients, state.PeerCertificates[0].SerialNumber.String())

			return nil
		},
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}

			go func() {
				defer func() { _ = conn.Close() }()

				reader := bufio.NewReader(conn)

				for {
					line, readErr := reader.ReadString('\n')
					if readErr != nil {
						return
					}

					l.mu.Lock()
					l.messages = append(l.messages, strings.TrimSpace(line))
					l.mu.Unlock()
				}
			}()
		}
	}()

	addr := ln.Addr().String()
	port, err := strconv.Atoi(addr[strings.LastIndex(addr, ":")+1:])
	require.NoError(t, err)

	return l, port
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()

	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
}

// TestSyslogStreamConfiguredByEnvironment sends through the server-wide
// syslog sink set up by SP_AUDIT_SYSLOG_*, with mutual TLS. A certificate
// file replaced on disk is used at the next dial, without a restart.
//
//nolint:paralleltest // t.Setenv
func TestSyslogStreamConfiguredByEnvironment(t *testing.T) {
	t.Cleanup(notifications.CloseSyslogConnections)

	serverCA, rotatedCA, clientCA := testsupport.NewTestCA(t), testsupport.NewTestCA(t), testsupport.NewTestCA(t)
	listener, port := startTLSSyslogListener(t, serverCA.ServerTLS(t), clientCA)

	dir := t.TempDir()
	caFile, certFile, keyFile := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "client.pem"),
		filepath.Join(dir, "client.key")

	clientCert, clientKey := clientCA.Issue(t, &testsupport.CertOptions{CommonName: "solidping", Client: true})
	writeFile(t, caFile, serverCA.PEM())
	writeFile(t, certFile, clientCert)
	writeFile(t, keyFile, clientKey)

	t.Setenv("SP_AUDIT_SYSLOG_HOST", "127.0.0.1")
	t.Setenv("SP_AUDIT_SYSLOG_PORT", strconv.Itoa(port))
	t.Setenv("SP_AUDIT_SYSLOG_CA_FILE", caFile)
	t.Setenv("SP_AUDIT_SYSLOG_CLIENT_CERT_FILE", certFile)
	t.Setenv("SP_AUDIT_SYSLOG_CLIENT_KEY_FILE", keyFile)
	t.Setenv("SP_AUDIT_SYSLOG_FRAMING", "newline")
	t.Setenv("SP_AUDIT_SYSLOG_APP_NAME", "solidping-prod")
	t.Setenv("SP_AUDIT_SYSLOG_CATEGORIES", "member")

	cfg, err := config.Load()
	require.NoError(t, err)
	require.NoError(t, auditsystem.Validate(t.Context(), cfg, time.Now()))

	specs, err := auditsystem.Specs(cfg)
	require.NoError(t, err)
	require.True(t, specs[1].Enabled)
	require.Equal(t, []string{"member"}, specs[1].Categories)

	resolver := &auditsystem.Resolver{Config: cfg}
	deliver := func(uid string) {
		sink, target, ok := resolver.Resolve(models.SystemSinkSyslog)
		require.True(t, ok)
		require.Nil(t, target.Guard, "the operator's collector is dialed directly")

		evt := auditstream.WireEvent{Organization: auditstream.WireOrganization{UID: "org-1", Slug: "acme"}}
		evt.UID = uid
		evt.EventType = string(models.EventTypeMemberJoined)
		evt.CreatedAt = time.Now()

		accepted, deliverErr := sink.Deliver(t.Context(), target, []auditstream.WireEvent{evt})
		require.NoError(t, deliverErr)
		require.Equal(t, 1, accepted)
	}

	deliver("evt-1")

	// The receiver's certificate and the client certificate are renewed on
	// disk; the next delivery dials again with the new files.
	listener.setServer(rotatedCA.ServerTLS(t))
	writeFile(t, caFile, rotatedCA.PEM())

	renewedCert, renewedKey := clientCA.Issue(t, &testsupport.CertOptions{CommonName: "solidping", Client: true})
	writeFile(t, certFile, renewedCert)
	writeFile(t, keyFile, renewedKey)

	deliver("evt-2")

	require.Eventually(t, func() bool {
		messages, _ := listener.snapshot()

		return len(messages) == 2
	}, 5*time.Second, 20*time.Millisecond)

	messages, clients := listener.snapshot()
	require.Contains(t, messages[0], "evt-1")
	require.Contains(t, messages[0], "solidping-prod")
	require.Contains(t, messages[0], `"slug":"acme"`)
	require.Contains(t, messages[1], "evt-2")
	require.Len(t, clients, 2, "one dial per certificate")
	require.NotEqual(t, clients[0], clients[1], "the renewed client certificate is used")
}
