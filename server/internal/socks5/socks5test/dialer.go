package socks5test

import (
	"testing"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checksocks5"
	"github.com/fclairamb/solidping/server/internal/integrations/socks5tunnel"
)

// Dialer validates this proxy as a tunnel hop and returns the dialer a checker
// would receive on its context.
func (s *Server) Dialer(t *testing.T) *socks5tunnel.Dialer {
	t.Helper()

	cfg := &checksocks5.SOCKS5Config{
		Host: s.Host, Port: s.Port, Username: s.Username, Password: s.Password, Timeout: 10 * time.Second,
	}

	dialer, err := socks5tunnel.Dial(t.Context(), cfg, nil)
	if err != nil {
		t.Fatalf("dial socks5 tunnel: %v", err)
	}

	return dialer
}
