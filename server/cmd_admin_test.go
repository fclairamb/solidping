package main

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/urfave/cli/v3"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/utils/passwords"
)

// runAdminReset runs `solidping admin reset-password` and returns its output.
func runAdminReset(t *testing.T, args ...string) (string, error) {
	t.Helper()

	// cli.Exit would end the test process.
	previous := cli.OsExiter
	cli.OsExiter = func(int) {}

	t.Cleanup(func() { cli.OsExiter = previous })

	var out bytes.Buffer

	root := buildRootCommand()
	root.Writer = &out
	root.ErrWriter = &out

	err := root.Run(context.Background(), append([]string{"solidping", "admin", "reset-password"}, args...))

	return out.String(), err
}

func TestAdminResetPasswordCommand(t *testing.T) {
	isolateEnv(t)
	t.Setenv("SP_BASE_URL", "https://solidping.acme.com")

	r := require.New(t)
	ctx := context.Background()

	// Each step opens the database of the command in turn, like a real run.
	withDB := func(run func(dbSvc *sqlite.Service)) {
		dbSvc, err := sqlite.New(ctx, sqlite.Config{DataDir: os.Getenv("SP_DB_DIR")})
		r.NoError(err)
		r.NoError(dbSvc.Initialize(ctx))
		run(dbSvc)
		r.NoError(dbSvc.Close())
	}

	_, err := runAdminReset(t)
	r.ErrorContains(err, "no super admin")

	withDB(func(dbSvc *sqlite.Service) {
		username := "alice"
		alice := models.NewUser("alice@acme.com")
		alice.Username = &username
		alice.SuperAdmin = true
		alice.TOTPEnabled = true
		r.NoError(dbSvc.CreateUser(ctx, alice))
	})

	out, err := runAdminReset(t)
	r.NoError(err)
	r.Contains(out, "Password reset for a super admin account.")
	r.Contains(out, "alice@acme.com")
	r.Regexp(`Username:\s+alice\n`, out)
	r.Contains(out, "Sign in at https://solidping.acme.com.")
	r.Contains(out, "had no password before")
	r.Contains(out, "Two-factor authentication is still on")
	r.NotContains(out, "WARNING")

	match := regexp.MustCompile(`Password:\s+(\S+)`).FindStringSubmatch(out)
	r.Len(match, 2)

	withDB(func(dbSvc *sqlite.Service) {
		alice, getErr := dbSvc.GetUserByEmail(ctx, "alice@acme.com")
		r.NoError(getErr)
		r.True(alice.MustChangePassword)
		r.True(passwords.Verify(match[1], *alice.PasswordHash))

		bob := models.NewUser("bob@acme.com")
		bob.SuperAdmin = true
		r.NoError(dbSvc.CreateUser(ctx, bob))
	})

	_, err = runAdminReset(t)
	r.ErrorContains(err, "alice@acme.com\n  bob@acme.com")

	_, err = runAdminReset(t, "carol@acme.com")
	r.ErrorContains(err, "carol@acme.com, nothing was changed")

	_, err = runAdminReset(t, "a", "b")
	r.ErrorContains(err, "usage:")

	// Local login off with an SSO provider: the password is useless until it
	// is turned on again.
	t.Setenv("SP_LOCAL_LOGIN_ENABLED", "false")
	t.Setenv("SP_GOOGLE_ENABLED", "true")
	t.Setenv("SP_GOOGLE_CLIENT_ID", "id")
	t.Setenv("SP_GOOGLE_CLIENT_SECRET", "secret")

	out, err = runAdminReset(t, "bob@acme.com")
	r.NoError(err)
	r.NotContains(out, "Username:")
	r.Contains(out, "WARNING: local login is off")
}
