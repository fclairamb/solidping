package datakey

import (
	"context"
	"fmt"

	"github.com/uptrace/bun"
	"github.com/uptrace/bun/dialect"
)

// Scope is what one rotation covers: an organization, or the system.
type Scope struct {
	// OrgUID is the organization, "" for the system scope.
	OrgUID string
	// Name labels the scope in logs and results (the org slug, or "system").
	Name string
}

// System reports whether it is the system scope.
func (s Scope) System() bool { return s.OrgUID == "" }

// item is one stored value of a sealed location.
type item struct {
	ID    string `bun:"id"`
	Value string `bun:"val"`
}

// rowSource reads and writes the sealed values of one location. A location
// reads in batches ordered by its key, resumable from the last id.
type rowSource interface {
	// list returns up to limit values after the given id.
	list(ctx context.Context, db bun.IDB, scope Scope, after string, limit int) ([]item, error)
	// write stores the new value of a row.
	write(ctx context.Context, db bun.IDB, it item, value string) error
}

// Location is one place the server stores values sealed by a data key.
type Location struct {
	// Kind names the location (`<table>.<column>`).
	Kind string
	// Org is true when the org data key seals it (system data key otherwise).
	Org bool
	// System is true when the system data key seals it.
	System bool
	source rowSource
	// rewrite finds the envelopes inside a stored value; nil is rewriteValue.
	rewrite func(string, resealFn) (string, bool, error)
}

// tableLocation is a sealed text/JSON column of a table with a single-column key.
type tableLocation struct {
	table   string
	pk      string
	pkUUID  bool
	col     string
	colType string // "jsonb" casts the written text on PostgreSQL
	orgCol  string // column holding the owning org; "" for system-only tables
	// orgOptional: the org column is NULL for system rows (jobs).
	orgOptional bool
	extraWhere  string
}

func isPG(db bun.IDB) bool {
	return db.Dialect().Name() == dialect.PG
}

func (t tableLocation) list(
	ctx context.Context, db bun.IDB, scope Scope, after string, limit int,
) ([]item, error) {
	pg := isPG(db)
	uuidArg := "?"

	if pg {
		uuidArg = "CAST(? AS uuid)"
	}

	query := "SELECT CAST(? AS TEXT) AS id, CAST(? AS TEXT) AS val FROM ? WHERE ? IS NOT NULL" +
		" AND CAST(? AS TEXT) LIKE '%AES-256-GCM%'"
	args := []any{bun.Ident(t.pk), bun.Ident(t.col), bun.Ident(t.table), bun.Ident(t.col), bun.Ident(t.col)}

	switch {
	case t.orgCol != "" && !scope.System():
		query += " AND ? = " + uuidArg
		args = append(args, bun.Ident(t.orgCol), scope.OrgUID)
	case t.orgCol != "" && t.orgOptional:
		query += " AND ? IS NULL"
		args = append(args, bun.Ident(t.orgCol))
	}

	if t.extraWhere != "" {
		query += " AND " + t.extraWhere
	}

	if after != "" {
		if t.pkUUID {
			query += " AND ? > " + uuidArg
		} else {
			query += " AND ? > ?"
		}

		args = append(args, bun.Ident(t.pk), after)
	}

	query += " ORDER BY ? LIMIT ?"
	args = append(args, bun.Ident(t.pk), limit)

	var items []item
	if err := db.NewRaw(query, args...).Scan(ctx, &items); err != nil {
		return nil, fmt.Errorf("list %s.%s: %w", t.table, t.col, err)
	}

	return items, nil
}

func (t tableLocation) write(ctx context.Context, db bun.IDB, it item, value string) error {
	pg := isPG(db)
	valueExpr, idExpr := "?", "?"

	if pg && t.colType != "" {
		valueExpr = "CAST(? AS " + t.colType + ")"
	}

	if pg && t.pkUUID {
		idExpr = "CAST(? AS uuid)"
	}

	_, err := db.ExecContext(ctx, "UPDATE ? SET ? = "+valueExpr+" WHERE ? = "+idExpr, //nolint:gosec // identifiers are constants
		bun.Ident(t.table), bun.Ident(t.col), value, bun.Ident(t.pk), it.ID)
	if err != nil {
		return fmt.Errorf("write %s.%s %s: %w", t.table, t.col, it.ID, err)
	}

	return nil
}

// tlsLocation is the certmagic key-value store: the value is bytes, sealed ones
// start with the marker prefix.
type tlsLocation struct{}

type tlsRow struct {
	Key   string `bun:"key"`
	Value []byte `bun:"value"`
}

func (tlsLocation) list(ctx context.Context, db bun.IDB, _ Scope, after string, limit int) ([]item, error) {
	var rows []tlsRow

	err := db.NewRaw("SELECT key, value FROM tls_storage WHERE key > ? ORDER BY key LIMIT ?", after, limit).
		Scan(ctx, &rows)
	if err != nil {
		return nil, fmt.Errorf("list tls_storage: %w", err)
	}

	items := make([]item, 0, len(rows))
	for _, row := range rows {
		items = append(items, item{ID: row.Key, Value: string(row.Value)})
	}

	return items, nil
}

func (tlsLocation) write(ctx context.Context, db bun.IDB, it item, value string) error {
	_, err := db.ExecContext(ctx, "UPDATE tls_storage SET value = ?, modified_at = CURRENT_TIMESTAMP WHERE key = ?",
		[]byte(value), it.ID)
	if err != nil {
		return fmt.Errorf("write tls_storage %s: %w", it.ID, err)
	}

	return nil
}

// rewriteTLS handles `$sp_tls_sealed:<envelope>`.
func rewriteTLS(value string, fn resealFn) (string, bool, error) {
	if len(value) < len(tlsSealedMarkerPrefix) || value[:len(tlsSealedMarkerPrefix)] != tlsSealedMarkerPrefix {
		return value, false, nil
	}

	out, changed, err := fn(value[len(tlsSealedMarkerPrefix):])
	if err != nil || !changed {
		return value, false, err
	}

	return tlsSealedMarkerPrefix + out, true, nil
}

const (
	notDEKRow = "key NOT LIKE 'encryption.%'"
)

// Locations lists every place a data key seals values in. The test that
// enumerates the sealing call sites (sealed_kinds_test.go) fails when a new
// one is added without an entry here.
func Locations() []Location {
	return []Location{
		// Organization data key.
		{Kind: "checks.config_private", Org: true,
			source: tableLocation{table: "checks", pk: "uid", pkUUID: true, col: "config_private", orgCol: "organization_uid"}},
		{Kind: "check_jobs.config_private", Org: true,
			source: tableLocation{table: "check_jobs", pk: "uid", pkUUID: true, col: "config_private", orgCol: "organization_uid"}},
		{Kind: "integrations.settings_private", Org: true,
			source: tableLocation{table: "integrations", pk: "uid", pkUUID: true, col: "settings_private", orgCol: "organization_uid"}},
		{Kind: "status_page_subscriber.endpoint_private", Org: true,
			source: tableLocation{
				table: "status_page_subscriber", pk: "uid", pkUUID: true, col: "endpoint_private", orgCol: "organization_uid",
			}},
		{Kind: "organization_providers.metadata_private", Org: true,
			source: tableLocation{
				table: "organization_providers", pk: "uid", pkUUID: true, col: "metadata_private", orgCol: "organization_uid",
			}},
		// Org jobs carry sealed template data under the org key, system jobs under the system key.
		{Kind: "jobs.config", Org: true, System: true,
			source: tableLocation{
				table: "jobs", pk: "uid", pkUUID: true, col: "config", colType: "jsonb",
				orgCol: "organization_uid", orgOptional: true,
			}},
		// System data key.
		{Kind: "parameters.value", System: true,
			source: tableLocation{table: "parameters", pk: "uid", pkUUID: true, col: "value", colType: "jsonb", extraWhere: notDEKRow}},
		{Kind: "app_settings.value", System: true,
			source: tableLocation{table: "app_settings", pk: "key", col: "value"}},
		{Kind: "jwt_signing_keys.secret", System: true,
			source: tableLocation{table: "jwt_signing_keys", pk: "kid", col: "secret"}},
		{Kind: "users.totp_secret", System: true,
			source: tableLocation{table: "users", pk: "uid", pkUUID: true, col: "totp_secret"}},
		{Kind: "device_auth_requests.token_value", System: true,
			source: tableLocation{table: "device_auth_requests", pk: "uid", pkUUID: true, col: "token_value"}},
		{Kind: "tls_storage.value", System: true, source: tlsLocation{}, rewrite: rewriteTLS},
	}
}

// For reports the locations a scope covers.
func For(scope Scope) []Location {
	var out []Location

	for _, loc := range Locations() {
		if (scope.System() && loc.System) || (!scope.System() && loc.Org) {
			out = append(out, loc)
		}
	}

	return out
}
