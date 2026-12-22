package email

import (
	"bytes"
	"log/slog"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/defaults"
)

//nolint:paralleltest // mutates the process-wide deployment mode
func TestIsBlockedSeedAddress(t *testing.T) {
	cases := []struct {
		name    string
		mode    string
		address string
		want    bool
	}{
		{"exact", config.DeploymentModeSelfHosted, defaults.Email, true},
		{"upper case", config.DeploymentModeSelfHosted, "ADMIN@SOLIDPING.IO", true},
		{"spaces", config.DeploymentModeSelfHosted, "  admin@solidping.io ", true},
		{"display name", config.DeploymentModeSelfHosted, "Admin <ADMIN@solidping.io>", true},
		{"mode unset", "", defaults.Email, true},
		{"another address of the domain", config.DeploymentModeSelfHosted, "support@solidping.io", false},
		{"another domain", config.DeploymentModeSelfHosted, "admin@acme.com", false},
		{"unparseable", config.DeploymentModeSelfHosted, "admin", false},
		{"saas", config.DeploymentModeSaaS, defaults.Email, false},
	}

	t.Cleanup(func() { SetDeploymentMode("") })

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			SetDeploymentMode(tc.mode)
			require.Equal(t, tc.want, IsBlockedSeedAddress(tc.address))
		})
	}
}

func TestCanReceive(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		address string
		want    bool
		wantLog string
	}{
		{"deliverable", "alice@acme.com", true, ""},
		{"empty", " ", false, ""},
		{"unparseable", "not-an-address", false, "invalid recipient address"},
		{"seed", defaults.Email, false, seedAddressWarning},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var buf bytes.Buffer

			logger := slog.New(slog.NewTextHandler(&buf, nil))
			require.Equal(t, tc.want, CanReceive(t.Context(), logger, tc.address, "template", "x.html"))

			if tc.wantLog == "" {
				require.Empty(t, buf.String())

				return
			}

			require.Contains(t, buf.String(), "level=WARN")
			require.Contains(t, buf.String(), tc.wantLog)
			require.Contains(t, buf.String(), "template=x.html")
			require.NotContains(t, buf.String(), "not-an-address")
		})
	}
}

// acceptingSMTP is an SMTP server that accepts everything and records the
// connections and the RCPT TO addresses.
type acceptingSMTP struct {
	mu          sync.Mutex
	connections int
	recipients  []string
	port        int
}

func (s *acceptingSMTP) seen() (int, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.connections, append([]string(nil), s.recipients...)
}

func newAcceptingSMTP(t *testing.T) *acceptingSMTP {
	t.Helper()

	lis, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = lis.Close() })

	server := &acceptingSMTP{port: lis.Addr().(*net.TCPAddr).Port} //nolint:forcetypeassert // TCP listener

	go func() {
		for {
			conn, acceptErr := lis.Accept()
			if acceptErr != nil {
				return
			}

			server.serve(conn)
		}
	}()

	return server
}

func (s *acceptingSMTP) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()

	s.mu.Lock()
	s.connections++
	s.mu.Unlock()

	proto := textproto.NewConn(conn)
	_ = proto.PrintfLine("220 acme.test ESMTP")

	for {
		line, err := proto.ReadLine()
		if err != nil {
			return
		}

		switch strings.ToUpper(strings.SplitN(line, " ", 2)[0]) {
		case "RCPT":
			s.mu.Lock()
			s.recipients = append(s.recipients, strings.Trim(line[len("RCPT TO:"):], "<> "))
			s.mu.Unlock()

			_ = proto.PrintfLine("250 OK")
		case "DATA":
			_ = proto.PrintfLine("354 go ahead")
			_, _ = proto.ReadDotLines()
			_ = proto.PrintfLine("250 queued")
		case "QUIT":
			_ = proto.PrintfLine("221 bye")

			return
		default:
			_ = proto.PrintfLine("250 acme.test")
		}
	}
}

//nolint:paralleltest // mutates the process-wide semaphore
func TestSend_SeedAddress(t *testing.T) {
	alice := "alice@acme.com"

	cases := []struct {
		name       string
		disabled   bool
		recipients Recipients
		want       []string
		wantErr    error
		wantWarn   bool
	}{
		{
			name: "seed alone", recipients: Recipients{To: []string{defaults.Email}},
			wantErr: ErrSeedAddress, wantWarn: true,
		},
		{
			name:       "seed in To with somebody else in CC only",
			recipients: Recipients{To: []string{defaults.Email}, CC: []string{alice}},
			wantErr:    ErrSeedAddress, wantWarn: true,
		},
		{
			name: "seed and another", recipients: Recipients{To: []string{defaults.Email, alice}},
			want: []string{alice}, wantWarn: true,
		},
		{
			name: "seed in CC and BCC",
			recipients: Recipients{
				To: []string{alice}, CC: []string{"Admin <admin@solidping.io>", "bob@acme.com"}, BCC: []string{defaults.Email},
			},
			want: []string{alice, "bob@acme.com"}, wantWarn: true,
		},
		{name: "no seed", recipients: Recipients{To: []string{alice}}, want: []string{alice}},
		{name: "email disabled", disabled: true, recipients: Recipients{To: []string{defaults.Email}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetSendSlots()
			t.Cleanup(resetSendSlots)

			r := require.New(t)
			server := newAcceptingSMTP(t)

			var buf bytes.Buffer

			sender := NewSender(&config.EmailConfig{
				Enabled: !tc.disabled, Host: "127.0.0.1", Port: server.port, From: "a@acme.test",
				Protocol: "none", AuthType: "noauth",
			}, slog.New(slog.NewTextHandler(&buf, nil)))

			before := append([]string(nil), tc.recipients.To...)
			msg := &Message{Recipients: tc.recipients, Subject: "Membership request", Text: "t"}

			result, err := sender.Send(t.Context(), msg)
			connections, recipients := server.seen()

			r.Equal(before, msg.Recipients.To, "the caller's message is not modified")
			r.Equal(tc.recipients, msg.Recipients)
			r.Equal(tc.want, recipients)

			if tc.wantWarn {
				r.Contains(buf.String(), "level=WARN msg=\""+seedAddressWarning+"\" subject=\"Membership request\"")
			} else {
				r.NotContains(buf.String(), "level=WARN")
			}

			if tc.wantErr != nil {
				r.ErrorIs(err, tc.wantErr)
				r.Nil(result)
				r.Zero(connections)

				return
			}

			r.NoError(err)
			r.Equal(!tc.disabled, result.Sent)
		})
	}
}
