// Package usage builds and sends the daily anonymous usage ping ("install
// pings"): counts, versions and host facts, never anything a user typed.
package usage

import (
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/version"
)

// Reasons the ping is off.
const (
	ReasonOptOut   = "opt_out"
	ReasonRunMode  = "run_mode"
	ReasonDevBuild = "dev_build"
)

// Run modes that never ping.
const (
	runModeTest = "test"
	runModeDemo = "demo"
)

// DevVersion is the version of a build without ldflags.
const devVersion = "dev"

// Enabled reports whether this process sends the ping, and when it does not,
// the reason.
func Enabled(cfg *config.Config) (bool, string) {
	switch {
	case cfg.Usage.Disabled:
		return false, ReasonOptOut
	case cfg.RunMode == runModeTest || cfg.RunMode == runModeDemo:
		return false, ReasonRunMode
	case version.Version == devVersion:
		return false, ReasonDevBuild
	default:
		return true, ""
	}
}
