package db

import (
	"reflect"
	"strings"

	"github.com/uptrace/bun"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// WorkerReturning is the RETURNING list of a workers upsert: the columns of
// models.Worker, quoted for the dialect of idb. Never `RETURNING *`: bun refuses
// to scan a column the model does not know, so an older binary running against
// a newer schema (a rolling deploy, a downgrade) could not register its worker
// any more (issue #1582).
func WorkerReturning(idb bun.IDB) bun.Safe {
	table := idb.Dialect().Tables().Get(reflect.TypeFor[models.Worker]())

	columns := make([]string, 0, len(table.Fields))
	for _, field := range table.Fields {
		columns = append(columns, string(field.SQLName))
	}

	return bun.Safe(strings.Join(columns, ", "))
}
