package signingring_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// allowedJWTSecretReaders are the only files that may read Auth.JWTSecret: the
// configuration that holds the deprecated value, the system configuration that
// resolves it, and the startup of the ring that imports it once.
func allowedJWTSecretReaders() []string {
	return []string{
		"internal/config/",
		"internal/systemconfig/",
		"internal/app/signing_keys.go",
	}
}

// TestNoCodeOutsideTheRingReadsTheJWTSecret fails when a non-ring caller reads
// Auth.JWTSecret (spec 2026-12-20-02): every signer and verifier goes through
// cfg.Auth.KeySource(), or the ring would be bypassed and a revoked key would
// keep working.
func TestNoCodeOutsideTheRingReadsTheJWTSecret(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("../..")
	require.NoError(t, err)

	var offenders []string

	for _, dir := range []string{"internal", "cmd"} {
		walkErr := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}

			rel, relErr := filepath.Rel(root, path)
			require.NoError(t, relErr)

			for _, allowed := range allowedJWTSecretReaders() {
				if strings.HasPrefix(filepath.ToSlash(rel), allowed) {
					return nil
				}
			}

			content, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}

			if strings.Contains(string(content), ".JWTSecret") {
				offenders = append(offenders, rel)
			}

			return nil
		})
		require.NoError(t, walkErr)
	}

	require.Empty(t, offenders, "these files read Auth.JWTSecret outside the key ring")
}
