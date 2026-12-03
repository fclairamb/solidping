package app

import (
	"context"
	"log/slog"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/dbfault"
	"github.com/fclairamb/solidping/server/internal/healthcheck"
)

// A node whose roles serve no API still answers the health probe on loopback,
// and reports a database fault there (issue #1215).
func TestChecksNodeAnswersTheHealthProbe(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	free, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	r.NoError(err)

	listen := free.Addr().String()
	r.NoError(free.Close())

	srv := &Server{
		config: &config.Config{
			Node:   config.NodeConfig{Role: config.NodeRoleChecks},
			Server: config.ServerConfig{Listen: listen},
		},
		dbFault: dbfault.NewLatch(slog.New(slog.DiscardHandler)),
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)

	go func() { done <- srv.serveAPIOrWait(ctx, ctx) }()

	url := healthcheck.URLFromListen(listen)

	r.Eventually(func() bool {
		return healthcheck.Check(ctx, url, healthcheck.DefaultTimeout) == nil
	}, 10*time.Second, 20*time.Millisecond, "a checks node answers 200")

	r.True(srv.dbFault.Report(ctx, errSchemaGone))
	r.ErrorContains(healthcheck.Check(ctx, url, healthcheck.DefaultTimeout), "503")

	cancel()

	select {
	case err := <-done:
		r.NoError(err)
	case <-time.After(10 * time.Second):
		r.Fail("serveAPIOrWait must return on shutdown")
	}
}
