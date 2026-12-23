// Package credmigrate implements the one-shot migration that walks every
// secret-bearing row whose private column is NULL but whose public column
// still has plaintext secrets, splits them, and encrypts the secret side
// under the org DEK.
//
// Idempotent: re-running on an already-encrypted database is a no-op
// (rows whose private column is non-NULL are skipped). Safe to run while
// the server is online — every UPDATE is per-row.
package credmigrate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/registry"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ErrDisabled is returned when the credentials service has no master key
// configured. The migration sweep needs encryption to be enabled.
var ErrDisabled = errors.New("credentials service disabled — set SP_ENCRYPTION_MASTER_KEY first")

// Stats reports per-resource progress so the caller (CLI or auto-migrate
// at startup) can print a human-readable summary.
type Stats struct {
	ChecksScanned, ChecksMigrated           int
	ConnectionsScanned, ConnectionsMigrated int
	ContactsScanned, ContactsMigrated       int
}

// Migrated reports how many rows were (or would be) encrypted.
func (s Stats) Migrated() int {
	return s.ChecksMigrated + s.ConnectionsMigrated + s.ContactsMigrated
}

// Options controls migration behavior.
type Options struct {
	// DryRun reports what would be encrypted without touching the database.
	DryRun bool
	// Logger is used for per-row progress; defaults to slog.Default().
	Logger *slog.Logger
}

// Run iterates checks and integration connections across every org and
// encrypts any plaintext secret keys it finds. Returns a Stats summary
// and an error on the first irrecoverable failure.
func Run(ctx context.Context, dbSvc db.Service, creds credentials.Service, opts Options) (Stats, error) {
	stats := Stats{}

	if creds == nil || !creds.Enabled() {
		return stats, ErrDisabled
	}

	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}

	orgs, err := dbSvc.ListOrganizations(ctx)
	if err != nil {
		return stats, fmt.Errorf("list organizations: %w", err)
	}

	// Public values written (or already present) during this sweep, so two
	// rows that would collapse onto the same (user, org, type, value) unique
	// tuple are skipped instead of violating the index.
	seenContacts := map[string]bool{}

	for _, org := range orgs {
		checkStats, err := migrateChecks(ctx, dbSvc, creds, org, opts, logger)
		if err != nil {
			return stats, err
		}

		stats.ChecksScanned += checkStats.scanned
		stats.ChecksMigrated += checkStats.migrated

		connStats, err := migrateConnections(ctx, dbSvc, creds, org, opts, logger)
		if err != nil {
			return stats, err
		}

		stats.ConnectionsScanned += connStats.scanned
		stats.ConnectionsMigrated += connStats.migrated

		contactStats, err := migrateContacts(ctx, dbSvc, creds, org, opts, logger, seenContacts)
		if err != nil {
			return stats, err
		}

		stats.ContactsScanned += contactStats.scanned
		stats.ContactsMigrated += contactStats.migrated
	}

	return stats, nil
}

type rowStats struct{ scanned, migrated int }

func migrateChecks(
	ctx context.Context, dbSvc db.Service, creds credentials.Service,
	org *models.Organization, opts Options, logger *slog.Logger,
) (rowStats, error) {
	stats := rowStats{}

	checks, _, err := dbSvc.ListChecks(ctx, org.UID, nil)
	if err != nil {
		return stats, fmt.Errorf("list checks for org %s: %w", org.UID, err)
	}

	for _, check := range checks {
		stats.scanned++

		if check.ConfigPrivate != nil && *check.ConfigPrivate != "" {
			continue
		}

		cfg, ok := registry.ParseConfig(checkerdef.CheckType(check.Type))
		if !ok {
			continue
		}

		secrets := credentials.SecretFieldsFor(cfg)
		if len(secrets) == 0 {
			continue
		}

		public, private := credentials.SplitConfig(check.Config, secrets)
		if len(private) == 0 {
			continue
		}

		stats.migrated++
		logger.InfoContext(ctx, "encrypt-credentials: check has plaintext secrets",
			"orgUid", org.UID, "checkUid", check.UID, "type", check.Type,
			"keys", credentials.SortedKeys(private), "dryRun", opts.DryRun)

		if opts.DryRun {
			continue
		}

		envelope, encErr := creds.EncryptForOrg(ctx, org.UID, private)
		if encErr != nil {
			return stats, fmt.Errorf("encrypt check %s: %w", check.UID, encErr)
		}

		keysJSON, mErr := json.Marshal(credentials.SortedKeys(private))
		if mErr != nil {
			return stats, fmt.Errorf("marshal keys for check %s: %w", check.UID, mErr)
		}

		keysStr := string(keysJSON)
		publicMap := models.JSONMap(public)
		update := &models.CheckUpdate{
			Config:            &publicMap,
			ConfigPrivate:     &envelope,
			ConfigPrivateKeys: &keysStr,
		}

		if updErr := dbSvc.UpdateCheck(ctx, check.UID, update); updErr != nil {
			return stats, fmt.Errorf("update check %s: %w", check.UID, updErr)
		}
	}

	return stats, nil
}

func migrateConnections(
	ctx context.Context, dbSvc db.Service, creds credentials.Service,
	org *models.Organization, opts Options, logger *slog.Logger,
) (rowStats, error) {
	stats := rowStats{}

	conns, err := dbSvc.ListChannels(ctx, &models.ListIntegrationsFilter{
		OrganizationUID: org.UID,
	})
	if err != nil {
		return stats, fmt.Errorf("list connections for org %s: %w", org.UID, err)
	}

	for _, conn := range conns {
		stats.scanned++

		if conn.SettingsPrivate != nil && *conn.SettingsPrivate != "" {
			continue
		}

		secrets := credentials.ConnectionSecretFields(conn.Type)
		if len(secrets) == 0 {
			continue
		}

		public, private := credentials.SplitConfig(conn.Settings, secrets)
		if len(private) == 0 {
			continue
		}

		stats.migrated++
		logger.InfoContext(ctx, "encrypt-credentials: connection has plaintext secrets",
			"orgUid", org.UID, "connectionUid", conn.UID, "type", conn.Type,
			"keys", credentials.SortedKeys(private), "dryRun", opts.DryRun)

		if opts.DryRun {
			continue
		}

		envelope, encErr := creds.EncryptForOrg(ctx, org.UID, private)
		if encErr != nil {
			return stats, fmt.Errorf("encrypt connection %s: %w", conn.UID, encErr)
		}

		keysJSON, mErr := json.Marshal(credentials.SortedKeys(private))
		if mErr != nil {
			return stats, fmt.Errorf("marshal keys for connection %s: %w", conn.UID, mErr)
		}

		keysStr := string(keysJSON)
		publicMap := models.JSONMap(public)
		update := &models.IntegrationUpdate{
			Settings:            &publicMap,
			SettingsPrivate:     &envelope,
			SettingsPrivateKeys: &keysStr,
		}

		if updErr := dbSvc.UpdateChannel(ctx, conn.UID, update); updErr != nil {
			return stats, fmt.Errorf("update connection %s: %w", conn.UID, updErr)
		}
	}

	return stats, nil
}

// migrateContacts splits the credential part of the secret-bearing user
// contacts (web push keys.auth, pushover_user keys) out of the public value
// column and seals it under the org data key. Same sweep shape as the checks
// and connections sweeps: skip already-split rows, per-row UPDATE.
func migrateContacts(
	ctx context.Context, dbSvc db.Service, creds credentials.Service,
	org *models.Organization, opts Options, logger *slog.Logger, seen map[string]bool,
) (rowStats, error) {
	return sweepContacts(ctx, dbSvc, org, opts, logger, seen, func(private map[string]any) (string, error) {
		return creds.EncryptForOrg(ctx, org.UID, private)
	})
}

// sweepContacts walks the org's secret-bearing contacts and rewrites each
// unsplit row through the given sealer. A contact whose public form would
// collide with one already written in this sweep is logged and SKIPPED, never
// boot-fatal: the (user_uid, organization_uid, type, value) unique index must
// not be violated, and one unreadable row must not fail the whole startup.
// A unique-constraint violation that still slips through (a pre-existing row
// written before this sweep started) is likewise logged and skipped.
func sweepContacts(
	ctx context.Context, dbSvc db.Service,
	org *models.Organization, opts Options, logger *slog.Logger,
	seen map[string]bool,
	seal func(private map[string]any) (string, error),
) (rowStats, error) {
	stats := rowStats{}

	contacts, err := dbSvc.ListUserContactsByTypes(ctx, org.UID, []string{
		models.UserContactTypeWebPush, models.UserContactTypePushover,
	})
	if err != nil {
		return stats, fmt.Errorf("list contacts for org %s: %w", org.UID, err)
	}

	for _, contact := range contacts {
		stats.scanned++

		// Already split — by the write path, an earlier run, or the plaintext
		// reconcile. A plaintext envelope still counts as sealed here.
		if contact.ValuePrivate != nil && *contact.ValuePrivate != "" {
			continue
		}

		public, private, hasSecret := credentials.SplitContactValue(contact.Type, contact.Value)
		if !hasSecret {
			continue
		}

		key := contact.UserUID + "|" + contact.OrganizationUID + "|" + contact.Type + "|" + public
		if seen[key] {
			logger.WarnContext(ctx,
				"contact credential hint collides with a row already written; skipping contact",
				"orgUid", org.UID, "contactUid", contact.UID, "type", contact.Type)
			continue
		}

		stats.migrated++
		logger.InfoContext(ctx, "encrypt-credentials: contact has plaintext credential",
			"orgUid", org.UID, "contactUid", contact.UID, "type", contact.Type, "dryRun", opts.DryRun)

		if opts.DryRun {
			continue
		}

		envelope, sealErr := seal(private)
		if sealErr != nil {
			return stats, fmt.Errorf("seal contact %s: %w", contact.UID, sealErr)
		}

		if updErr := updateContactSealed(ctx, dbSvc, contact.UID, public, envelope); updErr != nil {
			if db.IsUniqueViolation(updErr) {
				logger.WarnContext(ctx,
					"contact credential update hit a unique constraint; skipping contact",
					"orgUid", org.UID, "contactUid", contact.UID, "type", contact.Type)
				continue
			}

			return stats, fmt.Errorf("update contact %s: %w", contact.UID, updErr)
		}

		seen[key] = true
	}

	return stats, nil
}

// updateContactSealed writes the split public value plus the sealed envelope
// onto a user_contacts row. user_contacts has no db.Service update helper for
// these columns, so it goes through the shared bun handle (identical on
// SQLite and Postgres).
func updateContactSealed(
	ctx context.Context, dbSvc db.Service, uid, public, envelope string,
) error {
	if _, err := dbSvc.DB().NewUpdate().
		Model((*models.UserContact)(nil)).
		Set("value = ?", public).
		Set("value_private = ?", envelope).
		Set("updated_at = ?", time.Now()).
		Where("uid = ?", uid).
		Exec(ctx); err != nil {
		return fmt.Errorf("update user contact %s: %w", uid, err)
	}

	return nil
}
