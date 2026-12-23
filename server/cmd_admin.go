package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/fclairamb/solidping/server/internal/app"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
)

// sameDatabaseHint covers the usual cause of a missing account: with other
// SP_DB_* values than the server's, the command opens a new, empty database.
const sameDatabaseHint = "Check that the command runs with the same SP_DB_* settings as the server."

// adminCommand is `solidping admin reset-password`: what an operator with
// access to the server needs when nobody can sign in anymore. Its logs go to
// stderr, stdout carries the result.
func adminCommand() *cli.Command {
	return &cli.Command{
		Name:   "admin",
		Usage:  "Recover access to this server's accounts (needs its database)",
		Before: logToStderr,
		Commands: []*cli.Command{
			{
				Name: "reset-password",
				Usage: "Give an account a new generated password, to change at the next sign-in " +
					"(default: the super admin, when there is only one)",
				ArgsUsage: "[email or username]",
				Action:    adminResetPassword,
			},
		},
	}
}

func adminResetPassword(ctx context.Context, cmd *cli.Command) error {
	if cmd.Args().Len() > 1 {
		return cli.Exit("usage: solidping admin reset-password [email or username]", 1)
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}

	dbSvc, err := openDB(ctx, cfg)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := dbSvc.Close(); closeErr != nil {
			slog.ErrorContext(ctx, "Failed to close database service", "error", closeErr)
		}
	}()

	if initErr := dbSvc.Initialize(ctx); initErr != nil {
		return fmt.Errorf("init db: %w", initErr)
	}

	identifier := cmd.Args().First()

	reset, err := auth.NewService(dbSvc, cfg.Auth, cfg, nil, nil).OperatorResetPassword(ctx, identifier)
	if err != nil {
		return cli.Exit(adminResetPasswordError(identifier, err), 1)
	}

	// The base URL and the sign-in settings may be stored in the database. The
	// password is already reset: a failure here must not hide it.
	applyStoredConfig(ctx, cfg, dbSvc)

	out := io.Writer(os.Stdout)
	if root := cmd.Root(); root != nil && root.Writer != nil {
		out = root.Writer
	}

	printPasswordReset(out, reset, cfg.Server.BaseURL,
		systemconfig.ResolveLocalLogin(ctx, dbSvc, cfg).Enabled)

	return nil
}

// applyStoredConfig overlays the system parameters of the database on cfg.
func applyStoredConfig(ctx context.Context, cfg *config.Config, dbSvc db.Service) {
	sealed, err := app.BuildSystemParamSealer(cfg, dbSvc)
	if err == nil {
		err = systemconfig.NewService(sealed, cfg).Initialize(ctx)
	}

	if err != nil {
		slog.WarnContext(ctx, "Failed to read the settings stored in the database", "error", err)
	}
}

// adminResetPasswordError is the message of a refused reset, with what to do
// next. Nothing was changed.
func adminResetPasswordError(identifier string, err error) string {
	var several *auth.SeveralSuperAdminsError

	switch {
	case errors.As(err, &several):
		return "This server has several super admins, nothing was changed:\n\n  " +
			strings.Join(several.Emails, "\n  ") +
			"\n\nRun the command again with the one to reset: solidping admin reset-password <email>"
	case errors.Is(err, auth.ErrNoSuperAdmin):
		return "This database has no super admin, nothing was changed. " + sameDatabaseHint +
			"\n\nTo reset another account: solidping admin reset-password <email>"
	case errors.Is(err, auth.ErrUserNotFound):
		return "No account with the email or username " + identifier + ", nothing was changed. " + sameDatabaseHint
	default:
		return "reset-password failed: " + err.Error()
	}
}

// printPasswordReset writes the account, its new password and what could still
// stop it from signing in.
func printPasswordReset(out io.Writer, reset *auth.OperatorPasswordReset, baseURL string, localLogin bool) {
	kind := "an account"
	if reset.User.SuperAdmin {
		kind = "a super admin account"
	}

	_, _ = fmt.Fprintf(out, "Password reset for %s.\n\n  Email:     %s\n", kind, reset.User.Email)

	if username := reset.User.UsernameOrEmpty(); username != "" {
		_, _ = fmt.Fprintf(out, "  Username:  %s\n", username)
	}

	_, _ = fmt.Fprintf(out, "  Password:  %s\n\n", reset.Password)
	_, _ = fmt.Fprintf(out, "Sign in at %s. You will be asked to choose a new password.\n", baseURL)

	if !reset.HadPassword() {
		_, _ = fmt.Fprintln(out, "This account had no password before: it only signed in through SSO or LDAP.")
	}

	if reset.User.TOTPEnabled {
		_, _ = fmt.Fprintln(out, "Two-factor authentication is still on: its code is asked after the password.")
	}

	if !localLogin {
		_, _ = fmt.Fprintln(out, "\nWARNING: local login is off, so this password cannot be used yet. "+
			"Restart the server with "+config.EnvLocalLoginEnabled+"=true.")
	}
}
