//go:build !unix

package agentupdate

import "io/fs"

// noFollow has no open(2) equivalent here.
const noFollow = 0

// checkOwned is a no-op off Unix: self-update execs with syscall.Exec, which
// only exists there.
func checkOwned(string, fs.FileInfo) error {
	return nil
}
