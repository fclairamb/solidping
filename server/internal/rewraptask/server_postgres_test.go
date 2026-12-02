package rewraptask_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/postgres"
	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// portRewrapTaskPG is distinct from every other embedded-Postgres test port.
const portRewrapTaskPG = 15845

// TestRewrap_Postgres runs the main re-wrap path on a real Postgres: the
// targeted claim, the jsonb payload and the compare-and-set swap.
func TestRewrap_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: portRewrapTaskPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(t.Context()); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	runNewAgentGetsTheBlob(t, newHarnessOn(t, dbSvc, "acme-pg"))
}

// portRotationPG is distinct from every other embedded-Postgres test port.
const portRotationPG = 15847

// TestRotation_Postgres runs the re-wrap after a sealing key rotation on a
// real Postgres, and checks that the migration's backfill computes the same
// fingerprint as credentials.RecipientFingerprint (issue #1177 part B).
func TestRotation_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	dbSvc, err := postgres.New(t.Context(), &postgres.Config{Embedded: true, Port: portRotationPG, RunMode: "test"})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = dbSvc.Close() })

	if initErr := dbSvc.Initialize(t.Context()); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	_, recipient, err := credentials.GenerateSealingKeypair()
	require.NoError(t, err)

	var fingerprint string
	require.NoError(t, dbSvc.DB().QueryRowContext(t.Context(),
		"select substr(encode(sha256(convert_to(?, 'UTF8')), 'hex'), 1, 16)", recipient).Scan(&fingerprint))
	require.Equal(t, credentials.RecipientFingerprint(recipient), fingerprint)

	runSingleAgentRotation(t, newHarnessOn(t, dbSvc, "acme-pg"))
}
