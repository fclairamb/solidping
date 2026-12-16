package notifications

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// syslogListener is an in-process syslog receiver that parses the frames.
type syslogListener struct {
	t        *testing.T
	ln       net.Listener
	newline  bool
	mu       sync.Mutex
	messages []string
	accepts  int
	// reply is written to each connection after its first message.
	reply  string
	closed chan struct{}
	conns  []net.Conn
}

type listenerOptions struct {
	tls     *tls.Config
	newline bool
	reply   string
	addr    string
}

func startSyslogListener(t *testing.T, opts listenerOptions) *syslogListener {
	t.Helper()

	addr := opts.addr
	if addr == "" {
		addr = "127.0.0.1:0"
	}

	var (
		ln  net.Listener
		err error
	)

	if opts.tls != nil {
		ln, err = tls.Listen("tcp", addr, opts.tls)
	} else {
		ln, err = (&net.ListenConfig{}).Listen(t.Context(), "tcp", addr)
	}

	require.NoError(t, err)

	l := &syslogListener{
		t: t, ln: ln, newline: opts.newline, reply: opts.reply,
		closed: make(chan struct{}, 16),
	}
	t.Cleanup(l.stop)

	go l.serve()

	return l
}

func (l *syslogListener) stop() {
	_ = l.ln.Close()
	l.dropConnections()
}

func (l *syslogListener) dropConnections() {
	l.mu.Lock()
	defer l.mu.Unlock()

	for _, conn := range l.conns {
		_ = conn.Close()
	}
}

func (l *syslogListener) port() int {
	addr, ok := l.ln.Addr().(*net.TCPAddr)
	require.True(l.t, ok)

	return addr.Port
}

func (l *syslogListener) serve() {
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			return
		}

		l.mu.Lock()
		l.accepts++
		l.conns = append(l.conns, conn)
		l.mu.Unlock()

		go l.read(conn)
	}
}

func (l *syslogListener) read(conn net.Conn) {
	defer func() {
		_ = conn.Close()
		l.closed <- struct{}{}
	}()

	reader := bufio.NewReader(conn)

	for count := 1; ; count++ {
		msg, err := l.readFrame(reader)
		if err != nil {
			return
		}

		l.mu.Lock()
		l.messages = append(l.messages, msg)
		l.mu.Unlock()

		if count == 1 && l.reply != "" {
			_, _ = conn.Write([]byte(l.reply))
		}
	}
}

func (l *syslogListener) readFrame(reader *bufio.Reader) (string, error) {
	if l.newline {
		line, err := reader.ReadString('\n')
		if err != nil {
			return "", err
		}

		return strings.TrimSuffix(line, "\n"), nil
	}

	lengthText, err := reader.ReadString(' ')
	if err != nil {
		return "", err
	}

	length, err := strconv.Atoi(strings.TrimSpace(lengthText))
	if err != nil {
		return "", err
	}

	buf := make([]byte, length)
	if _, err := io.ReadFull(reader, buf); err != nil {
		return "", err
	}

	return string(buf), nil
}

func (l *syslogListener) snapshot() ([]string, int) {
	l.mu.Lock()
	defer l.mu.Unlock()

	return append([]string(nil), l.messages...), l.accepts
}

// waitMessages waits until the listener holds n messages.
func (l *syslogListener) waitMessages(n int) []string {
	l.t.Helper()

	var got []string

	require.Eventually(l.t, func() bool {
		got, _ = l.snapshot()

		return len(got) >= n
	}, 5*time.Second, 5*time.Millisecond)

	return got
}

func (l *syslogListener) waitClosed() {
	l.t.Helper()

	select {
	case <-l.closed:
	case <-time.After(5 * time.Second):
		l.t.Fatal("the listener's connection was not closed")
	}
}

func syslogTarget(uid string, settings models.JSONMap) *auditstream.Target {
	return &auditstream.Target{
		Integration: &models.Integration{
			UID: uid, OrganizationUID: "org-1", Type: models.ConnectionTypeSyslog, Settings: settings,
		},
		Logger:  slog.New(slog.DiscardHandler),
		BaseURL: "https://solidping.acme.test/",
	}
}

func syslogEvents(uids ...string) []auditstream.WireEvent {
	out := make([]auditstream.WireEvent, 0, len(uids))

	for _, uid := range uids {
		event := auditWireEvent()
		event.UID = uid
		out = append(out, event)
	}

	return out
}

// messageUID reads the uid of the JSON body of a syslog message.
func messageUID(t *testing.T, msg string) string {
	t.Helper()

	var decoded map[string]any
	require.NoError(t, json.Unmarshal([]byte(msg[strings.Index(msg, "{"):]), &decoded))

	uid, ok := decoded["uid"].(string)
	require.True(t, ok)

	return uid
}

func messageUIDs(t *testing.T, msgs []string) []string {
	t.Helper()

	out := make([]string, 0, len(msgs))
	for _, msg := range msgs {
		out = append(out, messageUID(t, msg))
	}

	return out
}

func plainSettings(port int) models.JSONMap {
	return models.JSONMap{"host": "127.0.0.1", "port": float64(port), "transport": "tcp"}
}

func TestSyslogSinkPlainTCPReusesTheConnection(t *testing.T) {
	t.Parallel()

	l := startSyslogListener(t, listenerOptions{})
	pool := newSyslogPool(time.Minute)
	sink := SyslogAuditSink{pool: pool}
	target := syslogTarget("chan-plain", plainSettings(l.port()))

	accepted, err := sink.Deliver(t.Context(), target, syslogEvents("e1", "e2"))
	require.NoError(t, err)
	require.Equal(t, 2, accepted)

	accepted, err = sink.Deliver(t.Context(), target, syslogEvents("e3"))
	require.NoError(t, err)
	require.Equal(t, 1, accepted)

	msgs := l.waitMessages(3)
	require.Equal(t, []string{"e1", "e2", "e3"}, messageUIDs(t, msgs), "exactly once, in order")
	require.True(t, strings.HasPrefix(msgs[0],
		"<109>1 2026-12-16T09:12:44.512000Z solidping.acme.test solidping - member.role_changed - {"), msgs[0])

	_, accepts := l.snapshot()
	require.Equal(t, 1, accepts, "one connection for both batches")
	require.Equal(t, 1, pool.dialCount())

	pool.closeAll()
	l.waitClosed()
}

func TestSyslogSinkNewlineFramingAndSettings(t *testing.T) {
	t.Parallel()

	l := startSyslogListener(t, listenerOptions{newline: true})
	settings := plainSettings(l.port())
	settings["framing"] = "newline"
	settings["facility"] = "local4"
	settings["appName"] = "acme-audit"
	settings["hostname"] = "sp1"

	_, err := SyslogAuditSink{}.Deliver(t.Context(), syslogTarget("chan-nl", settings), syslogEvents("n1"))
	require.NoError(t, err)

	msgs := l.waitMessages(1)
	require.True(t, strings.HasPrefix(msgs[0], "<165>1 2026-12-16T09:12:44.512000Z sp1 acme-audit - "), msgs[0])

	// The one-shot sink of the test endpoint closes its connection.
	l.waitClosed()
}

func TestSyslogSinkTLS(t *testing.T) {
	t.Parallel()

	ca := testsupport.NewTestCA(t)
	l := startSyslogListener(t, listenerOptions{tls: &tls.Config{
		Certificates: []tls.Certificate{ca.ServerTLS(t)}, MinVersion: tls.VersionTLS12,
	}})

	pool := newSyslogPool(time.Minute)
	target := syslogTarget("chan-tls", models.JSONMap{
		"host": "127.0.0.1", "port": float64(l.port()), "caCertificate": ca.PEM(),
	})

	for _, uid := range []string{"t1", "t2"} {
		accepted, err := SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents(uid))
		require.NoError(t, err)
		require.Equal(t, 1, accepted)
	}

	// A read timeout on a tls.Conn is recoverable: the second batch went on
	// the connection the first probe timed out on.
	require.Equal(t, []string{"t1", "t2"}, messageUIDs(t, l.waitMessages(2)))

	_, accepts := l.snapshot()
	require.Equal(t, 1, accepts)

	pool.closeAll()
}

func TestSyslogSinkTLSFailures(t *testing.T) {
	t.Parallel()

	ca := testsupport.NewTestCA(t)
	other := testsupport.NewTestCA(t)
	l := startSyslogListener(t, listenerOptions{tls: &tls.Config{
		Certificates: []tls.Certificate{ca.ServerTLS(t)}, MinVersion: tls.VersionTLS12,
	}})

	cases := map[string]struct {
		settings models.JSONMap
		want     string
	}{
		"wrong CA": {
			models.JSONMap{"host": "127.0.0.1", "port": float64(l.port()), "caCertificate": other.PEM()},
			"x509: certificate signed by unknown authority",
		},
		"system roots": {
			models.JSONMap{"host": "127.0.0.1", "port": float64(l.port())},
			"x509:",
		},
		"wrong server name": {
			models.JSONMap{
				"host": "127.0.0.1", "port": float64(l.port()), "caCertificate": ca.PEM(),
				"serverName": "siem.acme.test",
			},
			"x509: certificate is valid for localhost, not siem.acme.test",
		},
	}

	for name, tc := range cases {
		accepted, err := SyslogAuditSink{pool: newSyslogPool(time.Minute)}.Deliver(
			t.Context(), syslogTarget("chan-"+name, tc.settings), syslogEvents("x"))
		require.Error(t, err, name)
		require.Zero(t, accepted, name)
		require.Contains(t, err.Error(), tc.want, name)
	}
}

func TestSyslogSinkMutualTLS(t *testing.T) {
	t.Parallel()

	ca := testsupport.NewTestCA(t)
	l := startSyslogListener(t, listenerOptions{tls: &tls.Config{
		Certificates: []tls.Certificate{ca.ServerTLS(t)}, MinVersion: tls.VersionTLS12,
		ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: ca.Pool(),
	}})

	clientCert, clientKey := ca.Issue(t, &testsupport.CertOptions{CommonName: "solidping", Client: true})
	settings := models.JSONMap{
		"host": "127.0.0.1", "port": float64(l.port()), "caCertificate": ca.PEM(),
		"clientCertificate": clientCert, "clientKey": clientKey,
	}

	_, err := SyslogAuditSink{}.Deliver(t.Context(), syslogTarget("chan-mtls", settings), syslogEvents("m1"))
	require.NoError(t, err)
	require.Equal(t, []string{"m1"}, messageUIDs(t, l.waitMessages(1)))

	// Without the client certificate the receiver refuses the handshake: the
	// probe reads its alert, nothing is accepted.
	delete(settings, "clientCertificate")
	delete(settings, "clientKey")

	accepted, err := SyslogAuditSink{pool: newSyslogPool(time.Minute)}.Deliver(
		t.Context(), syslogTarget("chan-mtls-none", settings), syslogEvents("m2"))
	require.Error(t, err)
	require.Zero(t, accepted)
	require.NotContains(t, err.Error(), "PRIVATE KEY")
}

func TestSyslogSinkRetriesOnAFreshConnectionWhenThePeerClosed(t *testing.T) {
	t.Parallel()

	l := startSyslogListener(t, listenerOptions{})
	pool := newSyslogPool(time.Minute)
	sink := SyslogAuditSink{pool: pool}
	target := syslogTarget("chan-close", plainSettings(l.port()))

	_, err := sink.Deliver(t.Context(), target, syslogEvents("c1", "c2"))
	require.NoError(t, err)
	l.waitMessages(2)

	// The receiver drops the idle connection (a restart, a firewall).
	l.dropConnections()
	l.waitClosed()

	accepted, err := sink.Deliver(t.Context(), target, syslogEvents("c3", "c4"))
	require.NoError(t, err)
	require.Equal(t, 2, accepted)

	msgs := l.waitMessages(4)
	uids := messageUIDs(t, msgs)
	require.Equal(t, []string{"c1", "c2"}, uids[:2])
	require.Equal(t, []string{"c3", "c4"}, uids[len(uids)-2:], "at least once, in order")
	require.Equal(t, 2, pool.dialCount(), "the retry dialed a fresh connection")

	pool.closeAll()
}

func TestSyslogSinkReceiverDownThenBack(t *testing.T) {
	t.Parallel()

	l := startSyslogListener(t, listenerOptions{})
	port := l.port()
	l.stop()

	pool := newSyslogPool(time.Minute)
	target := syslogTarget("chan-down", plainSettings(port))

	accepted, err := SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents("d1"))
	require.Error(t, err)
	require.Zero(t, accepted, "nothing accepted: the cursor does not move")
	require.Contains(t, err.Error(), "connecting to 127.0.0.1:")

	back := startSyslogListener(t, listenerOptions{addr: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))})

	accepted, err = SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents("d1"))
	require.NoError(t, err)
	require.Equal(t, 1, accepted)
	require.Equal(t, []string{"d1"}, messageUIDs(t, back.waitMessages(1)))

	pool.closeAll()
}

func TestSyslogSinkEgressGuardRefusesAPrivateAddress(t *testing.T) {
	t.Parallel()

	l := startSyslogListener(t, listenerOptions{})
	target := syslogTarget("chan-guard", plainSettings(l.port()))
	target.Guard = egress.New(false)

	accepted, err := SyslogAuditSink{pool: newSyslogPool(time.Minute)}.Deliver(
		t.Context(), target, syslogEvents("g1"))
	require.Zero(t, accepted)

	var denied *egress.DeniedError
	require.ErrorAs(t, err, &denied)

	_, accepts := l.snapshot()
	require.Zero(t, accepts)
}

func TestSyslogSinkSettingsChangeAndIdleClose(t *testing.T) {
	t.Parallel()

	l := startSyslogListener(t, listenerOptions{})
	pool := newSyslogPool(50 * time.Millisecond)
	settings := plainSettings(l.port())
	target := syslogTarget("chan-idle", settings)

	_, err := SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents("i1"))
	require.NoError(t, err)

	// Idle: the pool closes the connection, the next batch dials again.
	l.waitClosed()

	_, err = SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents("i2"))
	require.NoError(t, err)
	require.Equal(t, 2, pool.dialCount())

	// A settings change of the dial closes the kept connection.
	pool.idle = time.Minute
	settings["port"] = strconv.Itoa(l.port())
	settings["appName"] = "other"

	_, err = SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents("i3"))
	require.NoError(t, err)
	require.Equal(t, 2, pool.dialCount(), "same dial settings: the connection is kept")

	other := startSyslogListener(t, listenerOptions{})
	settings["port"] = float64(other.port())

	_, err = SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents("i4"))
	require.NoError(t, err)
	require.Equal(t, 3, pool.dialCount())
	require.Equal(t, []string{"i4"}, messageUIDs(t, other.waitMessages(1)))

	CloseSyslogConnections()
	pool.closeAll()
}

func TestSyslogSinkPeerThatAnswersIsAlive(t *testing.T) {
	t.Parallel()

	l := startSyslogListener(t, listenerOptions{reply: "hello"})

	accepted, err := SyslogAuditSink{}.Deliver(
		t.Context(), syslogTarget("chan-reply", plainSettings(l.port())), syslogEvents("r1", "r2"))
	require.NoError(t, err)
	require.Equal(t, 2, accepted)
}

func TestSyslogSinkConfigErrors(t *testing.T) {
	t.Parallel()

	_, err := SyslogAuditSink{}.Deliver(t.Context(), syslogTarget("c", models.JSONMap{}), syslogEvents("x"))
	require.ErrorIs(t, err, ErrSyslogHostNotConfigured)

	setting, ok := MissingSetting(err)
	require.True(t, ok)
	require.Equal(t, "Host", setting)

	_, err = SyslogAuditSink{}.Deliver(t.Context(),
		syslogTarget("c", models.JSONMap{"host": "x", "transport": "udp"}), syslogEvents("x"))
	require.ErrorIs(t, err, ErrSyslogSettingsInvalid)

	bad := syslogEvents("x")
	bad[0].Payload = map[string]any{"f": func() {}}

	l := startSyslogListener(t, listenerOptions{})
	_, err = SyslogAuditSink{}.Deliver(t.Context(), syslogTarget("c", plainSettings(l.port())), bad)
	require.Error(t, err)

	require.Equal(t, 100, SyslogAuditSink{}.MaxBatch())
}

func TestAuditSinkForSyslog(t *testing.T) {
	t.Parallel()

	sink, ok := AuditSinkFor(models.ConnectionTypeSyslog)
	require.True(t, ok)
	require.Equal(t, SyslogAuditSink{pool: defaultSyslogPool}, sink)

	sink, ok = AuditTestSinkFor(models.ConnectionTypeSyslog)
	require.True(t, ok)
	require.Equal(t, SyslogAuditSink{}, sink)

	sink, ok = AuditTestSinkFor(models.ConnectionTypeOTLPLogs)
	require.True(t, ok)
	require.Equal(t, OTLPLogsAuditSink{}, sink)
}

func TestValidateSyslogSettings(t *testing.T) {
	t.Parallel()

	ca := testsupport.NewTestCA(t)
	cert, key := ca.Issue(t, &testsupport.CertOptions{CommonName: "solidping", Client: true})
	_, otherKey := ca.Issue(t, &testsupport.CertOptions{CommonName: "other", Client: true})
	expired, expiredKey := ca.Issue(t, &testsupport.CertOptions{
		CommonName: "old", Client: true, NotAfter: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC),
	})
	now := time.Now()

	good := []models.JSONMap{
		{"host": "siem.acme.test"},
		{"host": "siem.acme.test", "port": float64(1), "transport": "tls", "caCertificate": ca.PEM()},
		{"host": "siem.acme.test", "port": "65535", "transport": "tcp", "framing": "newline", "facility": float64(16)},
		{"host": "siem.acme.test", "clientCertificate": cert, "clientKey": key, "serverName": "siem"},
		{"host": "siem.acme.test", "appName": "acme", "hostname": "sp.acme.test", "facility": "authpriv"},
	}
	for _, settings := range good {
		require.NoError(t, ValidateSyslogSettings(t.Context(), nil, settings, now), "%v", settings)
	}

	bad := map[string]struct {
		settings models.JSONMap
		want     string
	}{
		"no host":           {models.JSONMap{}, "host is required"},
		"host not a string": {models.JSONMap{"host": 3}, "host must be a string"},
		"udp":               {models.JSONMap{"host": "h", "transport": "udp"}, "transport must be tls or tcp"},
		"port zero":         {models.JSONMap{"host": "h", "port": float64(0)}, "port must be"},
		"port too big":      {models.JSONMap{"host": "h", "port": float64(65536)}, "port must be"},
		"port fraction":     {models.JSONMap{"host": "h", "port": 1.5}, "port must be"},
		"port text":         {models.JSONMap{"host": "h", "port": "abc"}, "port must be"},
		"port bool":         {models.JSONMap{"host": "h", "port": true}, "port must be"},
		"tcp with CA": {
			models.JSONMap{"host": "h", "transport": "tcp", "caCertificate": ca.PEM()},
			"caCertificate is a TLS setting",
		},
		"tcp with serverName": {
			models.JSONMap{"host": "h", "transport": "tcp", "serverName": "x"},
			"serverName is a TLS setting",
		},
		"bad CA": {
			models.JSONMap{"host": "h", "caCertificate": "nope"},
			"caCertificate must be a PEM certificate",
		},
		"corrupt CA": {
			models.JSONMap{"host": "h", "caCertificate": "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----\n"},
			"caCertificate is not a valid certificate",
		},
		"key without cert": {
			models.JSONMap{"host": "h", "clientKey": key},
			"clientCertificate is required with clientKey",
		},
		"cert without key": {
			models.JSONMap{"host": "h", "clientCertificate": cert},
			"clientKey is required with clientCertificate",
		},
		"mismatched key": {
			models.JSONMap{"host": "h", "clientCertificate": cert, "clientKey": otherKey},
			"clientKey does not match",
		},
		"bad client cert": {
			models.JSONMap{"host": "h", "clientCertificate": "x", "clientKey": key},
			"clientCertificate must be a PEM",
		},
		"expired cert": {
			models.JSONMap{"host": "h", "clientCertificate": expired, "clientKey": expiredKey},
			"clientCertificate expired on 2026-01-02",
		},
		"framing":      {models.JSONMap{"host": "h", "framing": "lf"}, "framing must be"},
		"facility":     {models.JSONMap{"host": "h", "facility": "local9"}, "facility must be"},
		"app name":     {models.JSONMap{"host": "h", "appName": "a b"}, "appName must be"},
		"hostname":     {models.JSONMap{"host": "h", "hostname": strings.Repeat("h", 256)}, "hostname must be"},
		"private host": {models.JSONMap{"host": "127.0.0.1"}, "host:"},
	}

	for name, tc := range bad {
		guard := (*egress.Guard)(nil)
		if name == "private host" {
			guard = egress.New(false)
		}

		err := ValidateSyslogSettings(t.Context(), guard, tc.settings, now)
		require.ErrorIs(t, err, ErrSyslogSettingsInvalid, name)
		require.Contains(t, err.Error(), tc.want, name)
		require.NotContains(t, err.Error(), "PRIVATE KEY", name)
	}

	require.Empty(t, defaultSyslogHostname("::bad"))
	require.Equal(t, "solidping.acme.test", defaultSyslogHostname("https://solidping.acme.test:4000/x"))
}

func TestSyslogSinkKeptConnectionLostAndReceiverGone(t *testing.T) {
	t.Parallel()

	l := startSyslogListener(t, listenerOptions{})
	pool := newSyslogPool(time.Minute)
	target := syslogTarget("chan-gone", plainSettings(l.port()))

	_, err := SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents("k1"))
	require.NoError(t, err)
	l.waitMessages(1)

	// The receiver goes away: the kept connection fails, the fresh dial too.
	l.stop()
	l.waitClosed()

	accepted, err := SyslogAuditSink{pool: pool}.Deliver(t.Context(), target, syslogEvents("k2"))
	require.Error(t, err)
	require.Zero(t, accepted)

	// The one-shot sink reports the dial error too.
	_, err = SyslogAuditSink{}.Deliver(t.Context(), target, syslogEvents("k3"))
	require.ErrorContains(t, err, "connecting to")
}

func TestWriteSyslogBatchErrors(t *testing.T) {
	t.Parallel()

	client, server := net.Pipe()
	require.NoError(t, server.Close())
	require.ErrorContains(t, writeSyslogBatch(client, []byte("1 x")), "writing to the syslog receiver")

	require.NoError(t, client.Close())
	require.ErrorContains(t, writeSyslogBatch(client, []byte("1 x")), "writing to the syslog receiver")
}

func TestSyslogPortForms(t *testing.T) {
	t.Parallel()

	for raw, want := range map[any]int{nil: 6514, "": 6514, 601: 601, "1514": 1514, float64(514): 514} {
		port, err := syslogPort(raw, true)
		require.NoError(t, err)
		require.Equal(t, want, port)
	}

	port, err := syslogPort(" ", false)
	require.NoError(t, err)
	require.Equal(t, 514, port)

	// A PEM text with only a key holds no certificate.
	_, err = parsePEMCertificates("caCertificate",
		"-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n")
	require.ErrorContains(t, err, "caCertificate must be a PEM certificate")
}
