package postgres

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/testsupport"
)

// TestMigration060ExistingChecksReadNullSampleState_Postgres removes what
// Initialize applied from 060 (the marker column and the audit_streams table
// of the same release), seeds a check as an upgrading database would
// hold it, re-applies 060's file and asserts the row reads NULL (spec
// 2026-12-16-21).
func TestMigration060ExistingChecksReadNullSampleState_Postgres(t *testing.T) {
	t.Parallel()

	if testing.Short() {
		t.Skip("skipping embedded-postgres test in -short mode")
	}

	ctx := t.Context()
	r := require.New(t)

	svc, err := New(ctx, &Config{Embedded: true, Port: testsupport.FreePort(t), RunMode: runModeTest})
	if err != nil {
		testsupport.PostgresUnavailable(t, err)
	}

	t.Cleanup(func() { _ = svc.Close() })

	if initErr := svc.Initialize(ctx); initErr != nil {
		testsupport.PostgresInitFailed(t, initErr)
	}

	exec := func(query string, args ...any) {
		t.Helper()

		_, execErr := svc.DB().ExecContext(ctx, query, args...)
		r.NoError(execErr, query)
	}

	exec(`alter table checks drop column sample_state`)
	exec(`drop table audit_streams`)
	exec(`insert into organizations (uid, slug, name)
	      values ('00000000-0000-0000-0000-000000000060', 'acme-060', 'Acme')`)
	exec(`insert into checks (uid, organization_uid, slug, type, config, period)
	      values ('00000000-0000-0000-0000-000000006001', '00000000-0000-0000-0000-000000000060',
	              'pre-060', 'http', '{}', interval '1 minute')`)

	body, err := os.ReadFile(filepath.Join("migrations", "060_v0_70_0.tx.up.sql"))
	r.NoError(err)

	exec(string(body))

	var state *string
	r.NoError(svc.DB().QueryRowContext(ctx, `select sample_state from checks where slug = 'pre-060'`).Scan(&state))
	r.Nil(state, "an existing check is not a sample")
}
