package db_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// lastGrandfatheredMigration is the highest Postgres migration number written
// before the expand/contract rule existed. Those files are released and frozen,
// so their destructive statements stay as they are; every later file is
// checked. Never raise this to silence the test: mark the statement instead
// (see contractStepMarker).
const lastGrandfatheredMigration = 47

// contractStepMarker opts a destructive statement in: it must sit in a comment
// on one of the statement's lines and say why the previous release no longer
// reads what the statement removes, e.g.
//
//	alter table agents drop column legacy_key; -- contract-step: unread since v0.63.0
const contractStepMarker = "contract-step:"

// destructiveDDL matches the statements that break the previous release while
// a rolling deploy runs both versions against the migrated schema.
var destructiveDDL = regexp.MustCompile(
	`(?i)\b(rename\s+column|drop\s+column|drop\s+table|alter\s+table\s+(if\s+exists\s+)?(only\s+)?\S+\s+rename\s+to)\b`)

// TestPostgresMigrationsAreRollingDeployCompatible enforces the expand/contract
// rule of wiki/conventions/database.md: a Kubernetes rolling update migrates
// the schema at the new pod's startup while the previous release still serves
// on it, so a migration must not rename or drop a column or table the previous
// release reads. A rename once failed every agent query of the old replica for
// the length of the rollout.
//
// Only Postgres is checked: SQLite is a single process by construction, so it
// never runs two versions against one schema, and its table-rebuild idiom
// (create _new, copy, drop, rename) is how it changes a column at all.
func TestPostgresMigrationsAreRollingDeployCompatible(t *testing.T) {
	t.Parallel()

	files, err := filepath.Glob(filepath.Join("postgres", "migrations", "*.up.sql"))
	require.NoError(t, err)
	require.NotEmpty(t, files)

	for _, file := range files {
		name := filepath.Base(file)

		number, convErr := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		require.NoError(t, convErr, "migration %s must start with its number", name)

		if number <= lastGrandfatheredMigration {
			continue
		}

		body, readErr := os.ReadFile(file)
		require.NoError(t, readErr)

		for _, stmt := range destructiveStatements(string(body)) {
			t.Errorf("%s:%d: %q breaks the previous release during a rolling deploy. "+
				"Split it expand/contract (wiki/conventions/database.md § Rolling deploys), "+
				"or, in the contract release, mark it with a %q comment saying why "+
				"the previous release no longer reads it", name, stmt.line, stmt.text, contractStepMarker)
		}
	}
}

func TestDestructiveStatementsDetection(t *testing.T) {
	t.Parallel()

	sql := `-- drop column in a comment is ignored
alter table agents rename column a to b;
alter table agents
  drop column c;
alter table agents add column d text;
alter table only agents rename to agents_old;
drop table foo; -- contract-step: unread since v0.10.0
alter table agents -- contract-step: unread since v0.10.0
  drop column e;
DROP TABLE IF EXISTS bar;
`

	got := destructiveStatements(sql)

	lines := make([]int, 0, len(got))
	for _, stmt := range got {
		lines = append(lines, stmt.line)
	}

	require.Equal(t, []int{2, 3, 6, 10}, lines)
}

type destructiveStatement struct {
	line int
	text string
}

// destructiveStatements returns the statements of sql that match destructiveDDL
// and carry no contractStepMarker, with the line each starts on. Comments are
// stripped before matching, and a statement ends at a semicolon.
func destructiveStatements(sql string) []destructiveStatement {
	var (
		found     []destructiveStatement
		code      strings.Builder
		marked    bool
		startLine int
	)

	flush := func() {
		text := strings.Join(strings.Fields(code.String()), " ")
		if text != "" && !marked && destructiveDDL.MatchString(text) {
			found = append(found, destructiveStatement{line: startLine, text: text})
		}

		code.Reset()

		marked = false
		startLine = 0
	}

	for i, line := range strings.Split(sql, "\n") {
		codePart, comment, _ := strings.Cut(line, "--")
		if strings.Contains(comment, contractStepMarker) {
			marked = true
		}

		for {
			before, after, hasEnd := strings.Cut(codePart, ";")
			if startLine == 0 && strings.TrimSpace(before) != "" {
				startLine = i + 1
			}

			code.WriteString(before)
			code.WriteString(" ")

			if !hasEnd {
				break
			}

			flush()

			codePart = after
		}
	}

	flush()

	return found
}
