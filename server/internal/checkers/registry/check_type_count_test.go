package registry_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/plugins"
)

var checkTypeCountRe = regexp.MustCompile(`(?i)\b(\d{2})\+?\s+check[- ]types?\b`)

// countMismatches returns one message per "NN check types" in content that
// differs from want.
func countMismatches(name, content string, want int) []string {
	var out []string

	for i, line := range strings.Split(content, "\n") {
		for _, m := range checkTypeCountRe.FindAllStringSubmatch(line, -1) {
			if n, _ := strconv.Atoi(m[1]); n != want {
				out = append(out, fmt.Sprintf("%s:%d says %d check types, expected %d", name, i+1, n, want))
			}
		}
	}

	return out
}

// repoRoot resolves the repository root from this test file's own location,
// independent of the working directory go test is invoked from.
func repoRoot(t *testing.T) string {
	t.Helper()

	_, thisFile, _, ok := runtime.Caller(0)
	require.True(t, ok, "runtime.Caller failed")

	// This file lives at <root>/server/internal/checkers/registry/check_type_count_test.go.
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "..")
}

// scannedDocFiles lists the files (relative to root) that must carry the
// advertised check-type count. The docs site (fclairamb/solidping-docs) is a
// separate repository and is bumped by hand.
func scannedDocFiles() []string {
	return []string{"README.md"}
}

func scanFiles(t *testing.T, root string, files []string, want int) []string {
	t.Helper()

	out := make([]string, 0, len(files))

	for _, f := range files {
		content, err := os.ReadFile(filepath.Join(root, f))
		require.NoError(t, err, "reading %s", f)

		out = append(out, countMismatches(f, string(content), want)...)
	}

	return out
}

func TestAdvertisedCheckTypeCountInDocs(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	files := scannedDocFiles()

	require.Empty(t, scanFiles(t, root, files, checkerdef.AdvertisedCheckTypeCount()),
		"bump the number in these docs (or set ExcludedFromTally on the new type)")
}

// Loading a plugin never changes the advertised count (spec 2026-10-17-05):
// plugin metas are always ExcludedFromTally.
func TestPluginsLeaveTheAdvertisedCountUnchanged(t *testing.T) {
	t.Parallel()

	before := checkerdef.AdvertisedCheckTypeCount()

	set := plugins.Load(t.Context(), filepath.Join(repoRoot(t), "plugins"), nil)
	t.Cleanup(set.Close)

	require.Empty(t, set.Errors)
	require.Contains(t, set.Types, checkerdef.CheckType("x-gopher"))
	require.NotNil(t, checkerdef.GetCheckTypeMeta("x-gopher"), "positive control: the plugin is loaded")
	require.Equal(t, before, checkerdef.AdvertisedCheckTypeCount())
	require.NotContains(t, checkerdef.AdvertisedCheckTypes(), checkerdef.CheckType("x-gopher"))
}

func TestCheckTypeCountMatcher(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want int // number of mismatches against 43
	}{
		{"43 check types", 0},
		{"**43 check types**", 0},
		{"39 Check Types", 1},
		{"40+ check types", 1},
		{"43+ check types", 0},
		{"see check-types", 0},
		{"the check types page", 0},
	}

	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			require.Len(t, countMismatches("f.md", tt.in, 43), tt.want)
		})
	}
}

func TestCheckTypeCountFailureMessage(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "page.md"), []byte("ok\nWe have 40 check types\n"), 0o600))

	got := scanFiles(t, dir, []string{"page.md"}, 43)
	require.Equal(t, []string{"page.md:2 says 40 check types, expected 43"}, got)
}

// readmeCheckTypesRe matches a row of the README's "## Check types" table,
// shaped `| [Name](https://solidping.io/docs/features/<page>#<anchor>) | type | ... |`.
var readmeCheckTypesRe = regexp.MustCompile(
	"^\\| \\[[^]]+\\]\\(https://solidping\\.io/docs/features/([a-z-]+)(?:#([a-z0-9-]+))?\\) \\| `([a-z0-9_-]+)` \\|")

// readmeCheckTypeRow is one row of the README's check types table.
type readmeCheckTypeRow struct {
	page, anchor, checkType string
}

// readmeCheckTypeRows returns the rows of the README's "## Check types" table.
func readmeCheckTypeRows(readme string) []readmeCheckTypeRow {
	var rows []readmeCheckTypeRow

	inSection := false

	for _, l := range strings.Split(readme, "\n") {
		if strings.HasPrefix(l, "## ") {
			inSection = l == "## Check types"

			continue
		}

		if m := readmeCheckTypesRe.FindStringSubmatch(l); inSection && m != nil {
			rows = append(rows, readmeCheckTypeRow{page: m[1], anchor: m[2], checkType: m[3]})
		}
	}

	return rows
}

func TestReadmeCheckTypeTableMatchesRegistry(t *testing.T) {
	t.Parallel()

	root := repoRoot(t)
	content, err := os.ReadFile(filepath.Join(root, "README.md"))
	require.NoError(t, err)

	rows := readmeCheckTypeRows(string(content))

	listed := make([]string, 0, len(rows))

	for _, r := range rows {
		listed = append(listed, r.checkType)
	}

	want := make([]string, 0, checkerdef.AdvertisedCheckTypeCount())
	for _, ct := range checkerdef.AdvertisedCheckTypes() {
		want = append(want, string(ct))
	}

	require.ElementsMatch(t, want, listed, "README check types table must list every advertised check type once")
}

func TestReadmeCheckTypeRows(t *testing.T) {
	t.Parallel()

	readme := strings.Join([]string{
		"## Check types",
		"| Check | Type | What it checks |",
		"|---|---|---|",
		"| [TCP](https://solidping.io/docs/features/check-types#tcp) | `tcp` | Port |",
		"| [JavaScript](https://solidping.io/docs/features/javascript-checks) | `js` | Scripts |",
		"| TCP without a docs link | `udp` | not matched |",
		"## Inspiration",
		"| [TCP](https://solidping.io/docs/features/check-types#tcp) | `ssh` | outside the section |",
	}, "\n")

	require.Equal(t, []readmeCheckTypeRow{
		{page: "check-types", anchor: "tcp", checkType: "tcp"},
		{page: "javascript-checks", checkType: "js"},
	}, readmeCheckTypeRows(readme))
}
