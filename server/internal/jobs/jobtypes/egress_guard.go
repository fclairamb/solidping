package jobtypes

import (
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// egressGuardFrom returns the process's outbound-connection policy from the
// job context, or nil ("no policy") when jctx or its services are not wired.
func egressGuardFrom(jctx *jobdef.JobContext) *egress.Guard {
	if jctx == nil || jctx.Services == nil {
		return nil
	}

	return jctx.Services.EgressGuard
}
