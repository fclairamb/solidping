package jobtypes

import "github.com/fclairamb/solidping/server/internal/jobs/jobdef"

// SetSweepServerVersion pins the server version an outdated-agent sweep runner
// compares against (test builds are "dev" builds, which flag nothing).
func SetSweepServerVersion(run jobdef.JobRunner, serverVersion string) {
	if sweep, ok := run.(*AgentOutdatedSweepJobRun); ok {
		sweep.serverVersion = func() string { return serverVersion }
	}
}
