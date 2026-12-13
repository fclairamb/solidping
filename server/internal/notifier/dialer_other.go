//go:build !linux

package notifier

import (
	"syscall"
	"time"
)

// setTCPUserTimeout is a no-op outside Linux: TCP_USER_TIMEOUT is Linux-only.
// The listener then relies on TCP keepalive and the kernel's retransmission
// timeout, as before.
func setTCPUserTimeout(time.Duration) func(network, address string, c syscall.RawConn) error {
	return nil
}
