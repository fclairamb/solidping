package main

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"
)

const (
	// rcdRestartSec is how long daemon(8) waits before restarting a failed run.
	rcdRestartSec = 5
)

var (
	errRCName = errors.New("invalid rc.d service name")

	// rcNameRE is a shell variable name: rc.d derives <name>_enable and the
	// other rc.conf settings from the service name.
	rcNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
)

// checkRCName rejects a --name rc.d cannot use: it becomes the script's file
// name and the prefix of its rc.conf variables.
func checkRCName(name string) error {
	if !rcNameRE.MatchString(name) {
		return fmt.Errorf("%w %q: use letters, digits and '_', not starting with a digit", errRCName, name)
	}

	return nil
}

// rcdScriptDir is the folder of the local rc.d scripts, a variable for the tests.
var rcdScriptDir = "/usr/local/etc/rc.d" //nolint:gochecknoglobals // seam replaced by the tests

// rcdScriptPath is where install writes the rc.d script.
func rcdScriptPath(name string) string {
	return path.Join(rcdScriptDir, name)
}

// rcdShellQuote single-quotes one word for sh. Install already rejects quotes,
// whitespace and backslashes in the paths (checkSystemdPath), so this only
// guards against the shell expanding "$" or "*".
func rcdShellQuote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// rcdScript renders the rc.d script. daemon(8) supervises the server: it
// detaches from the caller's stdin, stdout and stderr (-f: without it, the
// caller of `service <name> start`, which reads its output until EOF, waits
// for as long as the server runs), writes the pid file, restarts a failed run after rcdRestartSec, forwards the
// SIGTERM of `service <name> stop` and sends stray output to syslog. The server
// logs to logs/ in the data folder (enterServiceDir), like on macOS.
//
// The account is <name>_runas, not <name>_user: rc.subr would run daemon
// itself through su for <name>_user, and daemon must start as root to write
// its pid file in /var/run.
func rcdScript(exe, name, absDir string) []byte {
	args := make([]string, 0, 7)
	for _, arg := range append([]string{exe}, serviceRunArgs(name, absDir)...) {
		args = append(args, rcdShellQuote(arg))
	}

	return fmt.Appendf(nil, `#!/bin/sh
#
# PROVIDE: %[1]s
# REQUIRE: LOGIN NETWORKING
# KEYWORD: shutdown
#
# SolidPing monitoring, written by "solidping service install".
# Settings, in /etc/rc.conf (sysrc %[1]s_runas=root):
#   %[1]s_enable    start at boot (install sets YES)
#   %[1]s_runas     account the server runs as (default %[2]s); ICMP
#                   checks need raw sockets, which only root may open
#   %[1]s_env_file  SP_* variables (default %[3]s/config.env)

. /etc/rc.subr

name=%[1]s
rcvar=%[1]s_enable

load_rc_config "$name"

: "${%[1]s_enable:=NO}"
: "${%[1]s_runas:=%[2]s}"
: "${%[1]s_env_file:=%[3]s/config.env}"

pidfile="/var/run/${name}.pid"
procname=/usr/sbin/daemon
command=/usr/sbin/daemon
command_args="-f -r -R %[4]d -P ${pidfile} -S -T ${name} -u ${%[1]s_runas} %[5]s"

run_rc_command "$1"
`, name, systemdServiceUser, absDir, rcdRestartSec, strings.Join(args, " "))
}
