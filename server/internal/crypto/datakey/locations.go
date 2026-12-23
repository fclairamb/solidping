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
	write(ctx context.Context, db bun.IDB, row item, value string) error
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

func (t *tableLocation) list(
	ctx context.Context, db bun.IDB, scope Scope, after string, limit int,
) ([]item, error) {
	postgres := isPG(db)
	uuidArg := "?"

	if postgres {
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

func (t *tableLocation) write(ctx context.Context, db bun.IDB, row item, value string) error {
	postgres := isPG(db)
	valueExpr, idExpr := "?", "?"

	if postgres && t.colType != "" {
		valueExpr = "CAST(? AS " + t.colType + ")"
	}

	if postgres && t.pkUUID {
		idExpr = "CAST(? AS uuid)"
	}

	query := "UPDATE ? SET ? = " + valueExpr + " WHERE ? = " + idExpr

	_, err := db.ExecContext(ctx, query,
		bun.Ident(t.table), bun.Ident(t.col), value, bun.Ident(t.pk), row.ID)
	if err != nil {
		return fmt.Errorf("write %s.%s %s: %w", t.table, t.col, row.ID, err)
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
	for index := range rows {
		items = append(items, item{ID: rows[index].Key, Value: string(rows[index].Value)})
	}

	return items, nil
}

func (tlsLocation) write(ctx context.Context, db bun.IDB, row item, value string) error {
	_, err := db.ExecContext(ctx, "UPDATE tls_storage SET value = ?, modified_at = CURRENT_TIMESTAMP WHERE key = ?",
		[]byte(value), row.ID)
	if err != nil {
		return fmt.Errorf("write tls_storage %s: %w", row.ID, err)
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
	// orgColumn is the column holding the owning organization.
	orgColumn = "organization_uid"
)

// orgLocation is a column sealed by the organization data key, owned by an org row.
func orgLocation(table, col string) *Location {
	return &Location{
		Kind: table + "." + col, Org: true,
		source: &tableLocation{table: table, pk: "uid", pkUUID: true, col: col, orgCol: orgColumn},
	}
}

// systemLocation is a column sealed by the system data key.
func systemLocation(table, pk string, pkUUID bool, col, colType, extraWhere string) *Location {
	return &Location{
		Kind: table + "." + col, System: true,
		source: &tableLocation{table: table, pk: pk, pkUUID: pkUUID, col: col, colType: colType, extraWhere: extraWhere},
	}
}

// Locations lists every place a data key seals values in. The test that
// enumerates the sealing call sites (sealed_kinds_test.go) fails when a new
// one is added without an entry here.
func Locations() []*Location {
	return []*Location{
		// Organization data key.
		orgLocation("checks", "config_private"),
		orgLocation("check_jobs", "config_private"),
		orgLocation("integrations", "settings_private"),
		orgLocation("user_contacts", "value_private"),
		orgLocation("status_page_subscriber", "endpoint_private"),
		orgLocation("organization_providers", "metadata_private"),
		// Jobs seal template data under the org key, or the system key for a job without an organization.
		{
			Kind: "jobs.config", Org: true, System: true,
			source: &tableLocation{
				table: "jobs", pk: "uid", pkUUID: true, col: "config", colType: "jsonb",
				orgCol: orgColumn, orgOptional: true,
			},
		},
		// System data key.
		systemLocation("parameters", "uid", true, "value", "jsonb", notDEKRow),
		systemLocation("app_settings", "key", false, "value", "", ""),
		systemLocation("signing_keys", "kid", false, "secret", "", ""),
		systemLocation("users", "uid", true, "totp_secret", "", ""),
		systemLocation("device_auth_requests", "uid", true, "token_value", "", ""),
		{Kind: "tls_storage.value", System: true, source: tlsLocation{}, rewrite: rewriteTLS},
	}
}

// For reports the locations a scope covers.
func For(scope Scope) []*Location {
	var out []*Location

	for _, loc := range Locations() {
		if (scope.System() && loc.System) || (!scope.System() && loc.Org) {
			out = append(out, loc)
		}
	}

	return out
}
