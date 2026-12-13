package notifier

import (
	"context"
	"net"
	"time"
)

// listenerTCPUserTimeout bounds how long data written on the LISTEN connection
// may stay unacknowledged before the kernel drops the connection.
//
// When the database host disappears without a FIN or RST (a host reboot), the
// keepalive ping's write sits in the retransmission queue until tcp_retries2
// gives up, about 15 minutes on Linux, and the listener receives no NOTIFY all
// that time. TCP keepalive does not help: it only probes idle sockets, not a
// socket with unacknowledged data. With this timeout the ping fails within one
// ticker period and pq.Listener reconnects (and the resync path runs).
const listenerTCPUserTimeout = 30 * time.Second

// listenerKeepAlive is the TCP keepalive period of the LISTEN connection, so an
// idle connection to a vanished peer is detected too.
const listenerKeepAlive = 15 * time.Second

// listenerDialer is the pq.Dialer of the LISTEN connection. It sets
// TCP_USER_TIMEOUT where the platform supports it (see setTCPUserTimeout).
type listenerDialer struct {
	d net.Dialer
}

func newListenerDialer() *listenerDialer {
	return &listenerDialer{d: net.Dialer{
		KeepAlive: listenerKeepAlive,
		Control:   setTCPUserTimeout(listenerTCPUserTimeout),
	}}
}

// Dial implements pq.Dialer.
func (l *listenerDialer) Dial(network, address string) (net.Conn, error) {
	return l.d.Dial(network, address)
}

// DialTimeout implements pq.Dialer.
func (l *listenerDialer) DialTimeout(network, address string, timeout time.Duration) (net.Conn, error) {
	d := l.d
	d.Timeout = timeout

	return d.Dial(network, address)
}

// DialContext implements pq.DialerContext.
func (l *listenerDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return l.d.DialContext(ctx, network, address)
}
