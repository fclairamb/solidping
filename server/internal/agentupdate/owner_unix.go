//go:build unix

package agentupdate

import (
	"fmt"
	"io/fs"
	"os"
	"syscall"
)

// noFollow refuses to open a symlink in the update directory.
const noFollow = syscall.O_NOFOLLOW

// checkOwned refuses info unless it is the agent's own and nobody else can
// write to it: owned by the agent's uid, not group- or world-writable.
func checkOwned(path string, info fs.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("%w: %s: no owner information", ErrUntrustedPath, path)
	}

	if uid := os.Geteuid(); int(stat.Uid) != uid {
		return fmt.Errorf("%w: %s is owned by uid %d, not %d", ErrUntrustedPath, path, stat.Uid, uid)
	}

	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("%w: %s is group- or world-writable (%s)", ErrUntrustedPath, path, info.Mode().Perm())
	}

	return nil
}
