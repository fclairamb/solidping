package signingring_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestNoCodeReadsTheJWTSecret fails when code reads the JWT secret of the
// versions before the key ring again (removed in v0.77.0, issue #1681): every
// signer and verifier goes through cfg.Auth.KeySource() or LinkKeySource(), or
// the ring would be bypassed and a revoked key would keep working.
func TestNoCodeReadsTheJWTSecret(t *testing.T) {
	t.Parallel()

	root, err := filepath.Abs("../..")
	require.NoError(t, err)

	// envcheck only names the variable, to warn that it is ignored.
	const allowed = "internal/envcheck/envcheck.go"

	var offenders []string

	for _, dir := range []string{"internal", "cmd", "pkg"} {
		walkErr := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}

			rel, relErr := filepath.Rel(root, path)
			require.NoError(t, relErr)

			if filepath.ToSlash(rel) == allowed {
				return nil
			}

			content, readErr := os.ReadFile(path)
			if readErr != nil {
				return readErr
			}

			for _, pattern := range []string{".JWTSecret", `"SP_AUTH_JWT_SECRET"`, `koanf:"jwt_secret"`} {
				if strings.Contains(string(content), pattern) {
					offenders = append(offenders, rel+": "+pattern)
				}
			}

			return nil
		})
		require.NoError(t, walkErr)
	}

	require.Empty(t, offenders, "these files read the removed JWT secret")
}
