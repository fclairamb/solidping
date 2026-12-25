package jobsvc

import (
	"math/rand/v2"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// DefaultMaxRetries is the retry budget of a job type that does not declare
// its own: 3 attempts total (original + 2 retries).
const DefaultMaxRetries = 2

// RetryPolicy is the retry budget of one job type: how many retries a
// retryable failure gets, and the backoff before each of them.
type RetryPolicy struct {
	// MaxRetries is the number of retries after the first attempt.
	MaxRetries int
	// Backoff is the delay before retry N+1 (index N). A retry past the end of
	// the list waits the last step. Every delay gets ±RetryJitter of jitter.
	Backoff []time.Duration
}

// Delay returns the backoff before the retry that follows attempt retryCount
// (0 for the original run), without jitter.
func (p RetryPolicy) Delay(retryCount int) time.Duration {
	if len(p.Backoff) == 0 {
		return 0
	}

	if retryCount < 0 {
		retryCount = 0
	}

	if retryCount >= len(p.Backoff) {
		return p.Backoff[len(p.Backoff)-1]
	}

	return p.Backoff[retryCount]
}

// LastStep returns the longest backoff step, the cap of a Retry-After hint.
func (p RetryPolicy) LastStep() time.Duration {
	if len(p.Backoff) == 0 {
		return 0
	}

	return p.Backoff[len(p.Backoff)-1]
}

// defaultRetryPolicy is used by every job type absent from retryPolicies. Its
// 15 min step is only reached through a Retry-After hint (the cap).
//
//nolint:gochecknoglobals // static policy, treated as a constant.
var defaultRetryPolicy = RetryPolicy{
	MaxRetries: DefaultMaxRetries,
	Backoff:    []time.Duration{1 * time.Minute, 5 * time.Minute, 15 * time.Minute},
}

// EmailRetryPolicy keeps an email job retrying for about an hour: an SMTP
// relay that refuses connections for a while (per-IP throttling, a restart,
// a rate limit) must not drop the message after a few minutes. It applies to
// `email` and `escalation_email` jobs and to `notification` jobs whose channel is an email channel
// (see RetryPolicyForJob). Slack, webhook and chat alerts keep the default
// budget: an alert an hour late is noise.
//
//nolint:gochecknoglobals // static policy, treated as a constant.
var EmailRetryPolicy = RetryPolicy{
	MaxRetries: 5,
	Backoff: []time.Duration{
		1 * time.Minute, 5 * time.Minute, 15 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	},
}

// jobTypeEmail mirrors jobdef.JobTypeEmail (jobdef imports this package, so
// it cannot be imported here); a jobtypes test asserts they match.
const jobTypeEmail = "email"

// jobTypeEscalationEmail mirrors jobdef.JobTypeEscalationEmail, for the same
// reason.
const jobTypeEscalationEmail = "escalation_email"

// jobTypeNotification mirrors jobdef.JobTypeNotification, for the same reason.
const jobTypeNotification = "notification"

// channelTypeEmail is the channel type of an email integration.
const channelTypeEmail = "email"

// retryPolicies holds the job types that declare their own retry budget. The
// worker (RetryJob) and the stuck-job reaper both read it through
// RetryPolicyForJob, so the paths can never disagree on the cap.
//
//nolint:gochecknoglobals // static lookup table, treated as a constant.
var retryPolicies = map[string]RetryPolicy{
	jobTypeEmail:           EmailRetryPolicy,
	jobTypeEscalationEmail: EmailRetryPolicy,
}

// RetryPolicyFor returns the retry budget of a job type.
func RetryPolicyFor(jobType string) RetryPolicy {
	if policy, ok := retryPolicies[jobType]; ok {
		return policy
	}

	return defaultRetryPolicy
}

// RetryPolicyForJob returns the retry budget of a job. It is RetryPolicyFor
// of its type, except that a notification job delivered over an email channel
// gets EmailRetryPolicy. The channel type is read from the job config's
// "channelType" key (jobtypes.NotificationJobConfig.ChannelType; a jobtypes
// test asserts the key matches). Jobs queued before it was recorded keep the
// default budget.
func RetryPolicyForJob(job *models.Job) RetryPolicy {
	if job == nil {
		return defaultRetryPolicy
	}

	if job.Type == jobTypeNotification {
		if channelType, _ := job.Config["channelType"].(string); strings.EqualFold(channelType, channelTypeEmail) {
			return EmailRetryPolicy
		}
	}

	return RetryPolicyFor(job.Type)
}

// RetryJitter is the relative spread applied to every backoff delay, so the
// clones of jobs that failed in the same instant do not come back together.
const RetryJitter = 0.2

// Jitter spreads delay uniformly within ±RetryJitter.
func Jitter(delay time.Duration) time.Duration {
	if delay <= 0 {
		return delay
	}

	factor := 1 - RetryJitter + rand.Float64()*2*RetryJitter

	return time.Duration(float64(delay) * factor)
}
