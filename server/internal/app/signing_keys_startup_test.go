package app

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
)

var errParameterDelete = errors.New("database unavailable")

// failingDeleteDB fails the deletion of system parameters.
type failingDeleteDB struct{ db.Service }

func (failingDeleteDB) DeleteSystemParameter(context.Context, string) error {
	return errParameterDelete
}

// TestSigningKeyRingStartupLogs checks that a start with no stored
// auth.jwt_secret, the normal case, logs no warning, and that a deletion that
// really fails still does.
//
//nolint:paralleltest // Swaps the process-global slog default logger.
func TestSigningKeyRingStartupLogs(t *testing.T) {
	const (
		warning = "cannot remove the unused auth.jwt_secret parameter"
		removed = "removed the stored auth.jwt_secret parameter, ignored since v0.77.0"
	)

	r := require.New(t)
	ctx := t.Context()

	var logs bytes.Buffer

	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })

	cfg := &config.Config{}
	raw := newSealTestDB(t)
	start := func(dbSvc db.Service) {
		server := &Server{config: cfg, dbService: dbSvc, signingKeyRing: NewSigningKeyRing(cfg, dbSvc)}
		r.NoError(server.initSigningKeyRing(ctx))
	}

	start(raw)
	r.NotContains(logs.String(), warning, "there is nothing to remove")
	r.NotContains(logs.String(), removed)

	r.NoError(raw.SetSystemParameter(ctx, storedJWTSecretParam, "acme-stored-secret", true))
	start(raw)
	r.NotContains(logs.String(), warning)
	r.Contains(logs.String(), removed)
	r.NotContains(logs.String(), "acme-stored-secret")

	stored, err := raw.GetSystemParameter(ctx, storedJWTSecretParam)
	r.NoError(err)
	r.Nil(stored, "the stored secret is removed")

	start(failingDeleteDB{Service: raw})
	r.Contains(logs.String(), warning)
}
