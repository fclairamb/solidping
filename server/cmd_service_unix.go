//go:build linux || freebsd

package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
)

// Seams for the system calls install and the lifecycle commands make, replaced
// by the tests so they run unprivileged and without systemd or rc.d.
var (
	geteuid        = os.Geteuid    //nolint:gochecknoglobals // seam
	executablePath = os.Executable //nolint:gochecknoglobals // seam
	lookupUser     = user.Lookup   //nolint:gochecknoglobals // seam
	chownPath      = os.Chown      //nolint:gochecknoglobals // seam
	// runCommand runs a command and returns its combined output.
	runCommand = func(ctx context.Context, name string, args ...string) ([]byte, error) { //nolint:gochecknoglobals // seam
		return exec.CommandContext(ctx, name, args...).CombinedOutput()
	}
)

// configEnvTemplate is the commented starter config.env install writes. Every
// SP_* variable overrides the matching config.yml key (SP_DB_URL is db.url),
// so the first start can be prepared with environment variables alone.
const configEnvTemplate = `# SolidPing environment configuration, loaded by the service (the systemd
# unit's EnvironmentFile=, or the rc.d script's env_file). Each SP_* variable overrides the matching config.yml
# key: SP_DB_URL is db.url. Uncomment what you need, then restart the service.
# Keep this file private: it can hold secrets (chmod 600).

# Email of the super admin created on the first start:
# SP_ADMIN_EMAIL=admin@example.com

# PostgreSQL instead of the default SQLite:
# SP_DB_TYPE=postgres
# SP_DB_URL=postgres://user:password@localhost:5432/solidping?sslmode=disable
`

// writeConfigEnv creates config.env in the data folder, owner-readable only
// since it can hold secrets, and hands it to the service user like the folder.
// A file that already exists is left alone: it may hold what the operator set.
func writeConfigEnv(dir string, owner int) error {
	path := filepath.Join(dir, "config.env")

	if _, err := os.Lstat(path); err == nil {
		return nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("check %s: %w", path, err)
	}

	if err := os.WriteFile(path, []byte(configEnvTemplate), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}

	if owner != -1 {
		if err := chownPath(path, owner, -1); err != nil {
			return fmt.Errorf("hand %s to %s: %w", path, systemdServiceUser, err)
		}
	}

	return nil
}

// othersCanExecute reports whether a user other than the owner can run exe:
// every parent folder must be searchable by others, and exe executable.
func othersCanExecute(exe string) bool {
	info, err := os.Stat(exe)
	if err != nil || info.Mode().Perm()&0o001 == 0 {
		return false
	}

	for dir := filepath.Dir(exe); ; dir = filepath.Dir(dir) {
		info, err = os.Stat(dir)
		if err != nil || info.Mode().Perm()&0o001 == 0 {
			return false
		}

		if dir == "/" {
			return true
		}
	}
}

// createSystemdServiceDir creates the data folder readable by its owner only:
// config.yml and the database hold secrets. owner, when not -1, is the uid the
// service runs as; the folder is handed to it. -1 is a user unit, which runs as
// the current user. A folder that already exists must pass checkServiceDir,
// and the parents of the folder must pass checkServiceDirParents.
func createSystemdServiceDir(dir string, owner int) error {
	parentOwners, dirOwners := trustedUIDs(), trustedUIDs(owner)
	if owner == -1 {
		parentOwners, dirOwners = trustedUIDs(os.Geteuid()), trustedUIDs(os.Geteuid())
	}

	if err := checkServiceDirParents(dir, parentOwners); err != nil {
		return err
	}

	if _, statErr := os.Lstat(dir); statErr == nil {
		return checkServiceDir(dir, dirOwners)
	} else if !errors.Is(statErr, fs.ErrNotExist) {
		return fmt.Errorf("check data folder %s: %w", dir, statErr)
	}

	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return fmt.Errorf("create parent of data folder %s: %w", dir, err)
	}

	// Fails if the folder appeared since the Lstat above, rather than adopting it.
	if err := os.Mkdir(dir, 0o700); err != nil {
		return fmt.Errorf("create data folder %s: %w", dir, err)
	}

	if owner != -1 {
		// -1 keeps the group: root's, which the folder mode shuts out anyway.
		if err := chownPath(dir, owner, -1); err != nil {
			return fmt.Errorf("hand data folder %s to %s: %w", dir, systemdServiceUser, err)
		}
	}

	return nil
}
