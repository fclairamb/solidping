// Package socks5test provides an in-process SOCKS5 proxy (RFC 1928 with RFC
// 1929 username/password auth) for tests.
//
// Like sshtunneltest's bastion, the proxy is the ONLY resolver of its
// forwarding table: a test can target a `.invalid` hostname that never
// resolves locally, so a passing probe proves the hostname crossed the proxy
// unresolved and that the connection really went through it.
package socks5test

import (
	"context"
	"io"
	"net"
	"strconv"
	"sync"
	"testing"

	"github.com/fclairamb/solidping/server/internal/socks5"
)

// Server is a running in-process SOCKS5 proxy.
type Server struct {
	// Host and Port address the proxy itself.
	Host string
	Port int
	// Username / Password are the accepted credentials. Both empty means the
	// proxy requires no authentication.
	Username string
	Password string

	listener net.Listener

	mu         sync.Mutex
	forwards   map[string]string
	rejections map[string]socks5.ReplyCode
	requested  []string
	conns      []net.Conn
}

// Start brings up a proxy requiring username/password authentication, torn
// down with the test.
func Start(t *testing.T) *Server {
	t.Helper()

	return start(t, "proxy-user", "proxy-pass")
}

// StartNoAuth brings up a proxy that requires no authentication.
func StartNoAuth(t *testing.T) *Server {
	t.Helper()

	return start(t, "", "")
}

func start(t *testing.T, username, password string) *Server {
	t.Helper()

	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	addr, _ := listener.Addr().(*net.TCPAddr)

	srv := &Server{
		Host:       "127.0.0.1",
		Port:       addr.Port,
		Username:   username,
		Password:   password,
		listener:   listener,
		forwards:   map[string]string{},
		rejections: map[string]socks5.ReplyCode{},
	}

	go srv.acceptLoop()

	t.Cleanup(srv.Close)

	return srv
}

// Close stops the proxy and drops every connection it holds. Safe to call
// more than once.
func (s *Server) Close() {
	_ = s.listener.Close()

	s.mu.Lock()
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()

	for _, conn := range conns {
		_ = conn.Close()
	}
}

// Addr is the proxy's own "host:port".
func (s *Server) Addr() string {
	return net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
}

// CheckConfig is the `socks5` check config that reaches this proxy.
func (s *Server) CheckConfig() map[string]any {
	cfg := map[string]any{"host": s.Host, "port": float64(s.Port)}
	if s.Username != "" {
		cfg["username"] = s.Username
		cfg["password"] = s.Password
	}

	return cfg
}

// Forward makes a CONNECT to requested ("host:port") reach actual.
func (s *Server) Forward(requested, actual string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.forwards[requested] = actual
}

// Reject makes a CONNECT to requested answer with code.
func (s *Server) Reject(requested string, code socks5.ReplyCode) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.rejections[requested] = code
}

// Requested returns every CONNECT target received, verbatim.
func (s *Server) Requested() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]string, len(s.requested))
	copy(out, s.requested)

	return out
}

func (s *Server) acceptLoop() {
	for {
		conn, err := s.listener.Accept()
		if err != nil {
			return
		}

		s.mu.Lock()
		s.conns = append(s.conns, conn)
		s.mu.Unlock()

		go s.serve(conn)
	}
}

func (s *Server) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	if !s.negotiate(conn) {
		return
	}

	target, ok := readConnect(conn)
	if !ok {
		return
	}

	s.mu.Lock()
	s.requested = append(s.requested, target)
	code, rejected := s.rejections[target]
	actual, known := s.forwards[target]
	s.mu.Unlock()

	if rejected {
		writeReply(conn, code)

		return
	}

	if !known {
		// What a real proxy answers for a target it cannot reach.
		writeReply(conn, socks5.ReplyHostUnreachable)

		return
	}

	upstream, err := (&net.Dialer{}).DialContext(context.Background(), "tcp", actual)
	if err != nil {
		writeReply(conn, socks5.ReplyConnectionRefused)

		return
	}

	defer func() { _ = upstream.Close() }()

	writeReply(conn, socks5.ReplySucceeded)
	pipe(conn, upstream)
}

// negotiate runs method selection and, when required, user/pass auth.
func (s *Server) negotiate(conn net.Conn) bool {
	head := make([]byte, 2)
	if _, err := io.ReadFull(conn, head); err != nil || head[0] != 0x05 {
		return false
	}

	methods := make([]byte, head[1])
	if _, err := io.ReadFull(conn, methods); err != nil {
		return false
	}

	want := byte(0x00)
	if s.Username != "" {
		want = 0x02
	}

	offered := false

	for _, method := range methods {
		if method == want {
			offered = true
		}
	}

	if !offered {
		_, _ = conn.Write([]byte{0x05, 0xFF})

		return false
	}

	if _, err := conn.Write([]byte{0x05, want}); err != nil {
		return false
	}

	if want == 0x00 {
		return true
	}

	user, pass, ok := readCredentials(conn)
	if !ok {
		return false
	}

	if user != s.Username || pass != s.Password {
		_, _ = conn.Write([]byte{0x01, 0x01})

		return false
	}

	_, err := conn.Write([]byte{0x01, 0x00})

	return err == nil
}

func readCredentials(conn net.Conn) (string, string, bool) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(conn, head); err != nil {
		return "", "", false
	}

	user := make([]byte, head[1])
	if _, err := io.ReadFull(conn, user); err != nil {
		return "", "", false
	}

	size := make([]byte, 1)
	if _, err := io.ReadFull(conn, size); err != nil {
		return "", "", false
	}

	pass := make([]byte, size[0])
	if _, err := io.ReadFull(conn, pass); err != nil {
		return "", "", false
	}

	return string(user), string(pass), true
}

func readConnect(conn net.Conn) (string, bool) {
	head := make([]byte, 4)
	if _, err := io.ReadFull(conn, head); err != nil || head[1] != 0x01 {
		return "", false
	}

	var host string

	switch head[3] {
	case 0x01, 0x04:
		size := 4
		if head[3] == 0x04 {
			size = 16
		}

		ip := make([]byte, size)
		if _, err := io.ReadFull(conn, ip); err != nil {
			return "", false
		}

		host = net.IP(ip).String()
	case 0x03:
		size := make([]byte, 1)
		if _, err := io.ReadFull(conn, size); err != nil {
			return "", false
		}

		name := make([]byte, size[0])
		if _, err := io.ReadFull(conn, name); err != nil {
			return "", false
		}

		host = string(name)
	default:
		writeReply(conn, socks5.ReplyAddressTypeNotSupported)

		return "", false
	}

	port := make([]byte, 2)
	if _, err := io.ReadFull(conn, port); err != nil {
		return "", false
	}

	return net.JoinHostPort(host, strconv.Itoa(int(port[0])<<8|int(port[1]))), true
}

func writeReply(conn net.Conn, code socks5.ReplyCode) {
	_, _ = conn.Write([]byte{0x05, byte(code), 0x00, 0x01, 0, 0, 0, 0, 0, 0})
}

// pipe copies bytes both ways until either side closes.
func pipe(client, upstream net.Conn) {
	var once sync.Once

	closeBoth := func() {
		_ = client.Close()
		_ = upstream.Close()
	}

	done := make(chan struct{}, 2)

	go func() {
		_, _ = io.Copy(upstream, client)

		once.Do(closeBoth)
		done <- struct{}{}
	}()

	go func() {
		_, _ = io.Copy(client, upstream)

		once.Do(closeBoth)
		done <- struct{}{}
	}()

	<-done
}
