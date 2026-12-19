package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// errUnsupportedPresentedTokenDialect is returned for a database dialect this helper does
// not know how to probe.
var errUnsupportedPresentedTokenDialect = errors.New("unsupported database dialect")

// HashPlaintextPresentedTokens is the data half of the hash-tokens-at-rest
// work (issue #1641, L-5): three columns that hold *presented* credentials in
// plaintext — status_page_subscriber.confirm_token,
// status_page_subscriber.unsubscribe_token and on_call_schedules.ical_secret —
// are hashed in place (SHA-256 hex, the same shape the lookups compare), in
// one transaction, soft-deleted rows included.
//
// It runs on every boot, right after HashPlaintextUserTokens, in both
// engines' Initialize. Like that helper it is idempotent and never guesses:
//
//   - confirm_token values carrying the "consumed:<uid>" sentinel are skipped
//     (they are not credentials), as are 64-char lowercase hex values, which
//     are already hashes — hashing them again would destroy the lookup;
//   - unsubscribe_token and ical_secret values that are already 64 hex are
//     skipped the same way.
//
// Rows are fully read before any update: SQLite may run the whole transaction
// on a single connection, so the UPDATE statements must not interleave with
// the SELECT's cursor. No SQL migration is involved — the columns keep their
// names and shape, only their contents change — and a process killed mid-run
// simply re-runs the whole thing on next boot.
//
// It must run before the server serves a request: the lookup paths prefer the
// hash, and while a legacy plaintext row would still match the plaintext
// fallback, the point of the feature is that the plaintext never sits at rest.
func HashPlaintextPresentedTokens(ctx context.Context, bunDB *bun.DB) (int, error) {
	// Table existence is probed BEFORE the transaction: SQLite may run the
	// whole transaction on a single connection, so querying the pool from
	// inside the tx closure would deadlock it.
	haveSubs, err := tableExists(ctx, bunDB, "status_page_subscriber")
	if err != nil {
		return 0, err
	}

	haveSchedules, err := tableExists(ctx, bunDB, "on_call_schedules")
	if err != nil {
		return 0, err
	}

	if !haveSubs && !haveSchedules {
		return 0, nil
	}

	hashed := 0

	err = bunDB.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// A database that failed (or was interrupted) mid-migration may not
		// have all three tables yet — a half-migrated SQLite file or a Postgres
		// schema caught before the affected migrations ran. Skip the tables
		// that do not exist; the boot that creates them re-runs this helper
		// right after, so nothing is missed.
		if haveSubs {
			n, subErr := hashSubscriberTokens(ctx, tx)
			if subErr != nil {
				return subErr
			}

			hashed += n
		}

		if !haveSchedules {
			return nil
		}

		n, schedErr := hashICalSecrets(ctx, tx)
		if schedErr != nil {
			return schedErr
		}

		hashed += n

		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("failed to hash plaintext presented tokens: %w", err)
	}

	// INFO only when the migration actually rewrote something: a fresh or
	// already-migrated database has nothing to report.
	level := slog.LevelDebug
	if hashed > 0 {
		level = slog.LevelInfo
	}

	slog.Log(ctx, level, "Hashed plaintext presented tokens at rest", "columns", hashed)

	return hashed, nil
}

// hashSubscriberTokens hashes the plaintext subscriber tokens of one
// transaction and returns how many columns it rewrote.
func hashSubscriberTokens(ctx context.Context, tx bun.Tx) (int, error) {
	subs, err := plaintextSubscriberTokens(ctx, tx)
	if err != nil {
		return 0, err
	}

	hashed := 0

	for i := range subs {
		row := &subs[i]

		updates := map[string]string{}
		if row.confirm != nil {
			updates["confirm_token"] = models.HashSubscriberToken(*row.confirm)
		}

		if row.unsub != nil {
			updates["unsubscribe_token"] = models.HashSubscriberToken(*row.unsub)
		}

		if err := updateSubscriberTokens(ctx, tx, row.uid, updates); err != nil {
			return 0, err
		}

		hashed += len(updates)
	}

	return hashed, nil
}

// hashICalSecrets hashes the plaintext iCal secrets of one transaction.
func hashICalSecrets(ctx context.Context, tx bun.Tx) (int, error) {
	schedules, err := plaintextICalSecrets(ctx, tx)
	if err != nil {
		return 0, err
	}

	hashed := 0

	for i := range schedules {
		row := &schedules[i]
		if _, execErr := tx.ExecContext(ctx,
			"UPDATE on_call_schedules SET ical_secret = ? WHERE uid = ?",
			models.HashOnCallICalSecret(row.secret), row.uid,
		); execErr != nil {
			return 0, fmt.Errorf("failed to hash ical secret %s: %w", row.uid, execErr)
		}

		hashed++
	}

	return hashed, nil
}

// isAlreadyHashed reports whether v is a 64-char lowercase hex digest, i.e.
// already the at-rest form.
func isAlreadyHashed(v string) bool {
	if len(v) != 64 {
		return false
	}

	for _, c := range v {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}

	return true
}

type subscriberTokenRow struct {
	uid     string
	confirm *string // nil = leave confirm_token untouched
	unsub   *string // nil = leave unsubscribe_token untouched
}

// plaintextSubscriberTokens reads the subscribers still holding a plaintext
// token, soft-deleted rows included (their plaintext must go too). A row with
// nothing to change is not returned. The confirm_token read skips the
// "consumed:" sentinel and already-hashed values.
func plaintextSubscriberTokens(ctx context.Context, tx bun.Tx) ([]subscriberTokenRow, error) {
	rows, err := tx.QueryContext(ctx,
		"SELECT uid, confirm_token, unsubscribe_token FROM status_page_subscriber")
	if err != nil {
		return nil, fmt.Errorf("failed to list subscriber tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []subscriberTokenRow

	for rows.Next() {
		var uid string
		var confirm, unsub *string
		if scanErr := rows.Scan(&uid, &confirm, &unsub); scanErr != nil {
			return nil, fmt.Errorf("failed to scan subscriber tokens: %w", scanErr)
		}

		row := subscriberTokenRow{uid: uid}

		if confirm != nil && *confirm != "" &&
			!strings.HasPrefix(*confirm, "consumed:") && !isAlreadyHashed(*confirm) {
			c := *confirm
			row.confirm = &c
		}

		if unsub != nil && *unsub != "" && !isAlreadyHashed(*unsub) {
			u := *unsub
			row.unsub = &u
		}

		if row.confirm != nil || row.unsub != nil {
			out = append(out, row)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate subscriber tokens: %w", err)
	}

	return out, nil
}

// updateSubscriberTokens hashes the named columns of one subscriber row.
func updateSubscriberTokens(ctx context.Context, tx bun.Tx, uid string, updates map[string]string) error {
	for column, hashed := range updates {
		if _, err := tx.ExecContext(ctx,
			"UPDATE status_page_subscriber SET "+column+" = ? WHERE uid = ?",
			hashed, uid,
		); err != nil {
			return fmt.Errorf("failed to hash subscriber %s (%s): %w", uid, column, err)
		}
	}

	return nil
}

type icalSecretRow struct {
	uid    string
	secret string
}

// tableExists reports whether the named table exists in the current schema,
// so a database caught mid-migration can skip the sections whose migrations
// have not run yet.
func tableExists(ctx context.Context, bunDB *bun.DB, table string) (bool, error) {
	var query string

	// Only the two engines this project ships (same rule as
	// userTokensHasColumn).
	dialectName := bunDB.Dialect().Name()
	//nolint:exhaustive // only the two engines this project ships are supported
	switch dialectName {
	case dialect.PG:
		query = `SELECT count(*) FROM information_schema.tables
			WHERE table_schema = current_schema() AND table_name = ?`
	case dialect.SQLite:
		query = `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`
	default:
		return false, fmt.Errorf("%w %q", errUnsupportedPresentedTokenDialect, dialectName)
	}

	var count int
	if err := bunDB.QueryRowContext(ctx, query, table).Scan(&count); err != nil {
		return false, fmt.Errorf("failed to check for table %s: %w", table, err)
	}

	return count > 0, nil
}

// plaintextICalSecrets reads the schedules still holding a plaintext iCal
// secret, soft-deleted rows included.
func plaintextICalSecrets(ctx context.Context, tx bun.Tx) ([]icalSecretRow, error) {
	rows, err := tx.QueryContext(ctx,
		"SELECT uid, ical_secret FROM on_call_schedules "+
			"WHERE ical_secret IS NOT NULL AND length(ical_secret) != 64")
	if err != nil {
		return nil, fmt.Errorf("failed to list plaintext ical secrets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []icalSecretRow

	for rows.Next() {
		var row icalSecretRow
		if scanErr := rows.Scan(&row.uid, &row.secret); scanErr != nil {
			return nil, fmt.Errorf("failed to scan ical secrets: %w", scanErr)
		}

		out = append(out, row)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("failed to iterate ical secrets: %w", err)
	}

	return out, nil
}
