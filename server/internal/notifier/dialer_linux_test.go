package notifier

import (
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// The LISTEN connection's socket carries TCP_USER_TIMEOUT, so a write to a
// vanished database host fails in seconds instead of after the kernel's
// ~15 minute retransmission timeout.
func TestListenerDialerSetsTCPUserTimeout(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	r.NoError(err)

	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		conn, acceptErr := ln.Accept()
		if acceptErr == nil {
			_ = conn.Close()
		}
	}()

	conn, err := newListenerDialer().DialContext(t.Context(), "tcp", ln.Addr().String())
	r.NoError(err)

	t.Cleanup(func() { _ = conn.Close() })

	tcpConn, ok := conn.(*net.TCPConn)
	r.True(ok)

	raw, err := tcpConn.SyscallConn()
	r.NoError(err)

	var got int

	var sockErr error

	r.NoError(raw.Control(func(fd uintptr) {
		got, sockErr = unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT)
	}))
	r.NoError(sockErr)
	r.Equal(int(listenerTCPUserTimeout.Milliseconds()), got)

	// Positive control: a plain dialer leaves the option at its default (0).
	plain, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", ln.Addr().String())
	r.NoError(err)

	t.Cleanup(func() { _ = plain.Close() })

	plainTCP, ok := plain.(*net.TCPConn)
	r.True(ok)

	rawPlain, err := plainTCP.SyscallConn()
	r.NoError(err)
	r.NoError(rawPlain.Control(func(fd uintptr) {
		got, sockErr = unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT)
	}))
	r.NoError(sockErr)
	r.Equal(0, got)
}

// Every pq.Dialer entry point dials with the timeout set, and a Unix socket
// (a local Postgres) is dialed without touching TCP options.
func TestListenerDialerEntryPoints(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	r.NoError(err)

	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}

			_ = conn.Close()
		}
	}()

	dialer := newListenerDialer()

	conn, err := dialer.Dial("tcp", ln.Addr().String())
	r.NoError(err)
	r.NoError(conn.Close())

	conn, err = dialer.DialTimeout("tcp", ln.Addr().String(), 5*time.Second)
	r.NoError(err)
	r.NoError(conn.Close())

	sock := filepath.Join(t.TempDir(), "pg.sock")

	unixLn, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", sock)
	r.NoError(err)

	t.Cleanup(func() { _ = unixLn.Close() })

	conn, err = dialer.Dial("unix", sock)
	r.NoError(err)
	r.NoError(conn.Close())
}
