package checkhttp

import (
	"os"
	"testing"

	"github.com/fclairamb/solidping/server/internal/version"
)

// TestMain sets the process-wide User-Agent once, before any test runs, as
// main.go does at startup. Setting it from the (parallel) tests themselves
// raced with the checks reading it (issue #1188).
func TestMain(m *testing.M) {
	if version.UserAgent == "" {
		version.UserAgent = version.DefaultUserAgent()
	}

	os.Exit(m.Run())
}
