package notifications

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math"
	"net"
	neturl "net/url"
	"strconv"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/auditstream/syslog"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
)

// Syslog sink (spec 2026-12-16-06 §1, §3).
const (
	// SyslogTransportTLS (the default, RFC 5425) and SyslogTransportTCP
	// (plain, RFC 6587) are the values of the transport setting.
	SyslogTransportTLS = "tls"
	SyslogTransportTCP = "tcp"

	syslogDefaultTLSPort = 6514
	syslogDefaultTCPPort = 514
	syslogMaxPort        = 65535
	syslogMaxBatch       = 100
	syslogDialTimeout    = 10 * time.Second
	syslogWriteTimeout   = 10 * time.Second
	// syslogProbeTimeout is how long the liveness probe reads after a batch:
	// a receiver sends nothing, so a timeout means the connection is open.
	syslogProbeTimeout = 200 * time.Millisecond
	// syslogIdleTimeout closes a kept connection nobody wrote to.
	syslogIdleTimeout = 5 * time.Minute

	syslogKeyHost              = "host"
	syslogKeyPort              = "port"
	syslogKeyTransport         = "transport"
	syslogKeyCACertificate     = "caCertificate"
	syslogKeyClientCertificate = "clientCertificate"
	// SyslogKeyClientKey is the sealed PEM private key of mutual TLS.
	SyslogKeyClientKey  = "clientKey"
	syslogKeyServerName = "serverName"
	syslogKeyFraming    = "framing"
	syslogKeyFacility   = "facility"
	syslogKeyAppName    = "appName"
	syslogKeyHostname   = "hostname"
)

var (
	// ErrSyslogSettingsInvalid wraps every refused syslog setting.
	ErrSyslogSettingsInvalid = errors.New("invalid syslog settings")
	// ErrSyslogHostNotConfigured is returned when the integration has no host.
	ErrSyslogHostNotConfigured = newConfigError("syslog host not configured", "Host")
	// ErrSyslogPeerClosed is a receiver that closed the connection.
	ErrSyslogPeerClosed = errors.New("the syslog receiver closed the connection")
)

// syslogSettings names the settings of a syslog integration (the drift guard
// reads its JSON tags). The values are read by parseSyslogSettings.
type syslogSettings struct {
	Host              string `json:"host"`
	Port              int    `json:"port"`
	Transport         string `json:"transport"`
	CACertificate     string `json:"caCertificate"`
	ClientCertificate string `json:"clientCertificate"`
	ClientKey         string `json:"clientKey"`
	ServerName        string `json:"serverName"`
	Framing           string `json:"framing"`
	Facility          string `json:"facility"`
	AppName           string `json:"appName"`
	Hostname          string `json:"hostname"`
}

// syslogConfig is a validated syslog integration.
type syslogConfig struct {
	host    string
	port    int
	tls     bool
	framing string
	options syslog.Options
	// tlsConfig is nil for plain TCP.
	tlsConfig *tls.Config
	// fingerprint identifies the dial settings: a kept connection whose
	// settings changed is closed and dialed again.
	fingerprint string
	// certificates are the parsed CA and client certificates, for the
	// expiry check at save time.
	certificates map[string][]*x509.Certificate
}

func (c *syslogConfig) addr() string { return net.JoinHostPort(c.host, strconv.Itoa(c.port)) }

func syslogInvalid(key, format string, args ...any) error {
	return fmt.Errorf("%w: %s %s", ErrSyslogSettingsInvalid, key, fmt.Sprintf(format, args...))
}

// syslogStrings reads the string settings, refusing a value of another type.
func syslogStrings(settings models.JSONMap) (map[string]string, error) {
	keys := []string{
		syslogKeyHost, syslogKeyTransport, syslogKeyCACertificate, syslogKeyClientCertificate,
		SyslogKeyClientKey, syslogKeyServerName, syslogKeyFraming, syslogKeyAppName, syslogKeyHostname,
	}
	out := make(map[string]string, len(keys))

	for _, key := range keys {
		raw, present := settings[key]
		if !present || raw == nil {
			continue
		}

		str, ok := raw.(string)
		if !ok {
			return nil, syslogInvalid(key, "must be a string")
		}

		out[key] = strings.TrimSpace(str)
	}

	return out, nil
}

// syslogPort reads the port: absent is the transport's default, else a whole
// number (JSON number or numeric string) from 1 to 65535.
func syslogPort(raw any, useTLS bool) (int, error) {
	var port float64

	switch value := raw.(type) {
	case nil:
		if useTLS {
			return syslogDefaultTLSPort, nil
		}

		return syslogDefaultTCPPort, nil
	case float64:
		port = value
	case int:
		port = float64(value)
	case string:
		if strings.TrimSpace(value) == "" {
			return syslogPort(nil, useTLS)
		}

		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return 0, syslogInvalid(syslogKeyPort, "must be a number from 1 to 65535")
		}

		port = float64(parsed)
	default:
		return 0, syslogInvalid(syslogKeyPort, "must be a number from 1 to 65535")
	}

	if port != math.Trunc(port) || port < 1 || port > syslogMaxPort {
		return 0, syslogInvalid(syslogKeyPort, "must be a number from 1 to 65535")
	}

	return int(port), nil
}

// defaultSyslogHostname is the host of server.base_url.
func defaultSyslogHostname(baseURL string) string {
	parsed, err := neturl.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return ""
	}

	return parsed.Hostname()
}

// parseSyslogSettings validates the settings and resolves their defaults. It
// never names key material in an error.
func parseSyslogSettings(settings models.JSONMap, baseURL string) (*syslogConfig, error) {
	values, err := syslogStrings(settings)
	if err != nil {
		return nil, err
	}

	cfg := &syslogConfig{host: values[syslogKeyHost], framing: values[syslogKeyFraming]}
	if cfg.host == "" {
		return nil, ErrSyslogHostNotConfigured
	}

	switch values[syslogKeyTransport] {
	case "", SyslogTransportTLS:
		cfg.tls = true
	case SyslogTransportTCP:
		for _, key := range []string{
			syslogKeyCACertificate, syslogKeyClientCertificate, SyslogKeyClientKey, syslogKeyServerName,
		} {
			if values[key] != "" {
				return nil, syslogInvalid(key, "is a TLS setting: it cannot be set with the tcp transport")
			}
		}
	default:
		return nil, syslogInvalid(syslogKeyTransport, "must be tls or tcp (UDP is not offered)")
	}

	if cfg.port, err = syslogPort(settings[syslogKeyPort], cfg.tls); err != nil {
		return nil, err
	}

	if err := parseSyslogOptions(cfg, settings, values, baseURL); err != nil {
		return nil, err
	}

	if cfg.tls {
		if err := buildSyslogTLS(cfg, values); err != nil {
			return nil, err
		}
	}

	cfg.fingerprint = strings.Join([]string{
		cfg.addr(), strconv.FormatBool(cfg.tls), values[syslogKeyServerName], values[syslogKeyCACertificate],
		values[syslogKeyClientCertificate], values[SyslogKeyClientKey],
	}, "\x00")

	return cfg, nil
}

// parseSyslogOptions reads the framing and the message header settings.
func parseSyslogOptions(cfg *syslogConfig, settings models.JSONMap, values map[string]string, baseURL string) error {
	if err := syslog.ValidateFraming(cfg.framing); err != nil {
		return fmt.Errorf("%w: %w", ErrSyslogSettingsInvalid, err)
	}

	facility, err := syslog.ParseFacility(settings[syslogKeyFacility])
	if err != nil {
		return fmt.Errorf("%w: %w", ErrSyslogSettingsInvalid, err)
	}

	if err := syslog.ValidateAppName(values[syslogKeyAppName]); err != nil {
		return fmt.Errorf("%w: %w", ErrSyslogSettingsInvalid, err)
	}

	if err := syslog.ValidateHostname(values[syslogKeyHostname]); err != nil {
		return fmt.Errorf("%w: %w", ErrSyslogSettingsInvalid, err)
	}

	hostname := values[syslogKeyHostname]
	if hostname == "" {
		hostname = defaultSyslogHostname(baseURL)
	}

	cfg.options = syslog.Options{Facility: facility, AppName: values[syslogKeyAppName], Hostname: hostname}

	return nil
}

// parsePEMCertificates reads every CERTIFICATE block of a PEM text.
func parsePEMCertificates(key, text string) ([]*x509.Certificate, error) {
	var certs []*x509.Certificate

	rest := []byte(text)

	for {
		var block *pem.Block

		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}

		if block.Type != "CERTIFICATE" {
			continue
		}

		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return nil, syslogInvalid(key, "is not a valid certificate: %v", err)
		}

		certs = append(certs, cert)
	}

	if len(certs) == 0 {
		return nil, syslogInvalid(key, "must be a PEM certificate")
	}

	return certs, nil
}

// buildSyslogTLS builds the TLS client configuration: TLS 1.2 at least, the
// custom CA replacing the system roots when set, the client certificate.
func buildSyslogTLS(cfg *syslogConfig, values map[string]string) error {
	cfg.certificates = map[string][]*x509.Certificate{}
	cfg.tlsConfig = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: values[syslogKeyServerName]}

	if cfg.tlsConfig.ServerName == "" {
		cfg.tlsConfig.ServerName = cfg.host
	}

	if caPEM := values[syslogKeyCACertificate]; caPEM != "" {
		certs, err := parsePEMCertificates(syslogKeyCACertificate, caPEM)
		if err != nil {
			return err
		}

		pool := x509.NewCertPool()
		for _, cert := range certs {
			pool.AddCert(cert)
		}

		cfg.tlsConfig.RootCAs = pool
		cfg.certificates[syslogKeyCACertificate] = certs
	}

	certPEM, keyPEM := values[syslogKeyClientCertificate], values[SyslogKeyClientKey]

	switch {
	case certPEM == "" && keyPEM == "":
		return nil
	case keyPEM == "":
		return syslogInvalid(SyslogKeyClientKey, "is required with clientCertificate")
	case certPEM == "":
		return syslogInvalid(syslogKeyClientCertificate, "is required with clientKey")
	}

	certs, err := parsePEMCertificates(syslogKeyClientCertificate, certPEM)
	if err != nil {
		return err
	}

	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return syslogInvalid(SyslogKeyClientKey, "does not match clientCertificate or is not a PEM private key")
	}

	cfg.tlsConfig.Certificates = []tls.Certificate{pair}
	cfg.certificates[syslogKeyClientCertificate] = certs[:1]

	return nil
}

// ValidateSyslogSettings checks a syslog integration at save time: every rule
// of parseSyslogSettings, the host under the egress policy, and no expired
// certificate.
func ValidateSyslogSettings(ctx context.Context, guard *egress.Guard, settings models.JSONMap, now time.Time) error {
	cfg, err := parseSyslogSettings(settings, "")
	if err != nil {
		if errors.Is(err, ErrSyslogHostNotConfigured) {
			return syslogInvalid(syslogKeyHost, "is required")
		}

		return err
	}

	if err := checkSenderHost(ctx, guard, cfg.host, ErrSyslogSettingsInvalid); err != nil {
		return fmt.Errorf("host: %w", err)
	}

	for _, key := range []string{syslogKeyCACertificate, syslogKeyClientCertificate} {
		for _, cert := range cfg.certificates[key] {
			if now.After(cert.NotAfter) {
				return syslogInvalid(key, "expired on %s", cert.NotAfter.UTC().Format(time.DateOnly))
			}
		}
	}

	return nil
}

// dialSyslog opens a connection to the receiver through the egress guard,
// with the TLS handshake for the tls transport.
func dialSyslog(ctx context.Context, guard *egress.Guard, cfg *syslogConfig) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, syslogDialTimeout)
	defer cancel()

	conn, err := guard.DialContext(dialCtx, "tcp", cfg.addr())
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", cfg.addr(), err)
	}

	if cfg.tlsConfig == nil {
		return conn, nil
	}

	tlsConn := tls.Client(conn, cfg.tlsConfig.Clone())
	if err := tlsConn.HandshakeContext(dialCtx); err != nil {
		_ = conn.Close()

		return nil, fmt.Errorf("TLS handshake with %s: %w", cfg.addr(), err)
	}

	return tlsConn, nil
}

// writeSyslogBatch writes the frames with a write deadline, then runs the
// liveness probe: a read that times out means the peer is still there; end
// of file, a reset or any other error means it closed, and nothing of the
// batch counts as accepted. The caller closes the connection on an error.
func writeSyslogBatch(conn net.Conn, frames []byte) error {
	if err := conn.SetWriteDeadline(time.Now().Add(syslogWriteTimeout)); err != nil {
		return fmt.Errorf("writing to the syslog receiver: %w", err)
	}

	if _, err := conn.Write(frames); err != nil {
		return fmt.Errorf("writing to the syslog receiver: %w", err)
	}

	if err := conn.SetReadDeadline(time.Now().Add(syslogProbeTimeout)); err != nil {
		return fmt.Errorf("probing the syslog receiver: %w", err)
	}

	var buf [512]byte

	_, err := conn.Read(buf[:])

	var netErr net.Error

	switch {
	case err == nil:
		// The receiver said something (a syslog receiver should not): it is
		// alive.
	case errors.As(err, &netErr) && netErr.Timeout():
		// Nothing to read: the connection is open.
	default:
		return fmt.Errorf("%w: %w", ErrSyslogPeerClosed, err)
	}

	return conn.SetReadDeadline(time.Time{})
}

// SyslogAuditSink writes audit events as RFC 5424 messages over TCP or TLS.
// With a pool, the connection is kept between batches (one per stream per
// process); without one, each Deliver dials, sends and closes (the test
// endpoint).
type SyslogAuditSink struct {
	pool *syslogPool
}

// MaxBatch is 100 messages per write.
func (SyslogAuditSink) MaxBatch() int { return syslogMaxBatch }

// Deliver writes the batch. Syslog has no acknowledgment: the batch is
// accepted when the write succeeded and the probe found the connection open,
// else none of it is.
func (s SyslogAuditSink) Deliver(
	ctx context.Context, target *auditstream.Target, events []auditstream.WireEvent,
) (int, error) {
	cfg, err := parseSyslogSettings(target.Integration.Settings, target.BaseURL)
	if err != nil {
		return 0, err
	}

	var frames bytes.Buffer

	for i := range events {
		msg, fmtErr := syslog.Format(&events[i], cfg.options)
		if fmtErr != nil {
			return 0, fmtErr
		}

		frames.Write(syslog.Frame(msg, cfg.framing))
	}

	if s.pool == nil {
		conn, dialErr := dialSyslog(ctx, target.Guard, cfg)
		if dialErr != nil {
			return 0, dialErr
		}

		defer func() {
			_ = conn.Close()
		}()

		if err := writeSyslogBatch(conn, frames.Bytes()); err != nil {
			return 0, err
		}

		return len(events), nil
	}

	if err := s.pool.send(ctx, target, cfg, frames.Bytes()); err != nil {
		return 0, err
	}

	return len(events), nil
}

// SystemSyslogAuditSink is the sink of the server-wide syslog stream (spec
// 2026-12-16-07 §3): the delivery sink, with its kept connection.
func SystemSyslogAuditSink() auditstream.Sink {
	return SyslogAuditSink{pool: defaultSyslogPool}
}
