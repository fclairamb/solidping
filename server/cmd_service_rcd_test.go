package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckRCName(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"solidping", "solidping_eu", "_sp2"} {
		require.NoError(t, checkRCName(name), name)
	}

	for _, name := range []string{"", "2solidping", "solid-ping", "solid.ping", "../etc", "solid ping"} {
		require.ErrorIs(t, checkRCName(name), errRCName, name)
	}
}

func TestRCDScriptPath(t *testing.T) {
	t.Parallel()

	require.Equal(t, "/usr/local/etc/rc.d/solidping", rcdScriptPath("solidping"))
}

func TestRCDScript(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	script := string(rcdScript("/usr/local/bin/solidping", "solidping", "/var/db/solidping"))

	r.Equal(`#!/bin/sh
#
# PROVIDE: solidping
# REQUIRE: LOGIN NETWORKING
# KEYWORD: shutdown
#
# SolidPing monitoring, written by "solidping service install".
# Settings, in /etc/rc.conf (sysrc solidping_runas=root):
#   solidping_enable    start at boot (install sets YES)
#   solidping_runas     account the server runs as (default solidping); ICMP
#                   checks need raw sockets, which only root may open
#   solidping_env_file  SP_* variables (default /var/db/solidping/config.env)

. /etc/rc.subr

name=solidping
rcvar=solidping_enable

load_rc_config "$name"

: "${solidping_enable:=NO}"
: "${solidping_runas:=solidping}"
: "${solidping_env_file:=/var/db/solidping/config.env}"

pidfile="/var/run/${name}.pid"
procname=/usr/sbin/daemon
command=/usr/sbin/daemon
command_args="-f -r -R 5 -P ${pidfile} -S -T ${name} -u ${solidping_runas} `+
		`'/usr/local/bin/solidping' 'service' 'run' '--name' 'solidping' '--dir' '/var/db/solidping'"

run_rc_command "$1"
`, script)
}

// TestRCDScriptParses runs the script through `sh -n`, which reads it without
// executing anything: a quoting mistake shows up here rather than at boot.
func TestRCDScriptParses(t *testing.T) {
	t.Parallel()

	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}

	path := filepath.Join(t.TempDir(), "solidping_eu")
	require.NoError(t, os.WriteFile(path, rcdScript("/opt/sp$1/solidping", "solidping_eu", "/srv/sp*"), 0o600))

	out, err := exec.CommandContext(t.Context(), sh, "-n", path).CombinedOutput()
	require.NoError(t, err, string(out))
}
