package notifier

import (
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// setTCPUserTimeout returns a net.Dialer Control function that sets
// TCP_USER_TIMEOUT on TCP sockets. Unix sockets are left alone.
func setTCPUserTimeout(timeout time.Duration) func(network, address string, c syscall.RawConn) error {
	return func(network, _ string, rawConn syscall.RawConn) error {
		if !strings.HasPrefix(network, "tcp") {
			return nil
		}

		var sockErr error

		err := rawConn.Control(func(fd uintptr) {
			sockErr = unix.SetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT, int(timeout.Milliseconds()))
		})
		if err != nil {
			return err
		}

		return sockErr
	}
}
