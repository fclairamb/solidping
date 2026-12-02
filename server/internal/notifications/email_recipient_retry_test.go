package notifications

import (
	"context"
	"log/slog"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

const (
	retryAlice = "alice@acme.example"
	retryBob   = "bob@acme.example"
)

// scriptedEmailSender answers each send with fn and counts what was accepted
// per recipient.
type scriptedEmailSender struct {
	fn       func(to string) error
	attempts []string
	accepted map[string]int
}

func (s *scriptedEmailSender) Send(_ context.Context, msg *email.Message) (*email.SendResult, error) {
	to := msg.Recipients.To[0]
	s.attempts = append(s.attempts, to)

	if err := s.fn(to); err != nil {
		return nil, err
	}

	if s.accepted == nil {
		s.accepted = map[string]int{}
	}

	s.accepted[to]++

	return &email.SendResult{Sent: true, MessageID: "mid-" + to, ServerResponse: "250 queued"}, nil
}

func newRetryHarness(t *testing.T, sender *scriptedEmailSender, to ...string) (*Payload, *jobdef.JobContext) {
	t.Helper()

	recipients := make([]any, 0, len(to))
	for _, address := range to {
		recipients = append(recipients, address)
	}

	checkName := "API health"
	payload := &Payload{
		EventType: eventTypeIncidentCreated,
		Check:     &models.Check{Name: &checkName, Type: "http"},
		Incident:  &models.Incident{UID: "inc-1", StartedAt: time.Now()},
		Integration: &models.Integration{
			Settings: models.JSONMap{"to": recipients},
		},
	}

	jctx := &jobdef.JobContext{
		Services:  &services.Registry{EmailSender: sender, EmailFormatter: newTestFormatter(t)},
		AppConfig: &config.Config{},
		Logger:    slog.Default(),
	}

	return payload, jctx
}

func rateLimited() error {
	return &textproto.Error{Code: 452, Msg: "4.4.5 Rate limit exceeded, try again later"}
}

// Bob is refused with a 452 for 20 minutes of retries, then accepted: every
// recipient gets exactly one email and the last attempt succeeds.
func TestEmailSender_RateLimitedRecipientIsRetriedAlone(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	var elapsed time.Duration

	sender := &scriptedEmailSender{fn: func(to string) error {
		if strings.EqualFold(to, retryBob) && elapsed < 20*time.Minute {
			return rateLimited()
		}

		return nil
	}}

	var (
		delivered  []string
		transcript string
		attempts   int
	)

	steps := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 15 * time.Minute}

	for {
		attempts++
		r.LessOrEqual(attempts, 6, "too many attempts")

		payload, jctx := newRetryHarness(t, sender, retryAlice, strings.ToUpper(retryBob[:1])+retryBob[1:])
		payload.DeliveredRecipients = delivered
		payload.PriorTranscript = transcript

		err := (&EmailSender{}).Send(t.Context(), jctx, payload)
		delivered = payload.DeliveredRecipients

		if payload.DeliveryDetails != nil {
			transcript = payload.DeliveryDetails.ResponseBody
		}

		if err == nil {
			break
		}

		r.True(jobdef.IsRetryable(err))

		elapsed += steps[min(attempts-1, len(steps)-1)]
	}

	r.Equal(1, sender.accepted[retryAlice], "alice is served exactly once")
	r.Equal(1, sender.accepted["Bob@acme.example"], "bob is served exactly once")
	// Bob's rate limit stops each attempt, alice is never tried again.
	r.Equal(1, countOf(sender.attempts, retryAlice))
	r.GreaterOrEqual(elapsed, 20*time.Minute)
	r.Contains(transcript, "failed:", "the refusals are in the transcript")
	r.Contains(transcript, "recipients: "+retryAlice, "every attempt is in the transcript")
}

func countOf(list []string, value string) int {
	n := 0

	for _, item := range list {
		if item == value {
			n++
		}
	}

	return n
}

// A transient, non-rate-limit refusal of the first recipient does not keep the
// second one from being served in the same attempt.
func TestEmailSender_TransientRefusalDoesNotStopOthers(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	sender := &scriptedEmailSender{fn: func(to string) error {
		if to == retryAlice {
			return &textproto.Error{Code: 451, Msg: "4.3.0 Temporary mailbox problem"}
		}

		return nil
	}}

	payload, jctx := newRetryHarness(t, sender, retryAlice, retryBob)

	err := (&EmailSender{}).Send(t.Context(), jctx, payload)
	r.Error(err)
	r.True(jobdef.IsRetryable(err))
	r.Equal(1, sender.accepted[retryBob])
	r.Equal([]string{retryBob}, payload.DeliveredRecipients, "only bob is left out of the retry")
}

// A rate-limit refusal ends the attempt: nobody after it is tried, both are
// left for the retry.
func TestEmailSender_RateLimitStopsTheAttempt(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	sender := &scriptedEmailSender{fn: func(string) error { return rateLimited() }}

	payload, jctx := newRetryHarness(t, sender, retryAlice, retryBob)

	err := (&EmailSender{}).Send(t.Context(), jctx, payload)
	r.True(jobdef.IsRetryable(err))
	r.Equal([]string{retryAlice}, sender.attempts, "bob is not tried after the rate limit")
	r.Empty(payload.DeliveredRecipients)
}

// A 5xx on one recipient abandons that address only: the other is served and
// the job is not failed nor retried for the refused one.
func TestEmailSender_PermanentRefusalIsAbandoned(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	sender := &scriptedEmailSender{fn: func(to string) error {
		if to == retryAlice {
			return &textproto.Error{Code: 550, Msg: "5.1.1 No such user"}
		}

		return nil
	}}

	payload, jctx := newRetryHarness(t, sender, retryAlice, retryBob)

	r.NoError((&EmailSender{}).Send(t.Context(), jctx, payload))
	r.Equal(1, sender.accepted[retryBob])
	r.ElementsMatch([]string{retryAlice, retryBob}, payload.DeliveredRecipients)
	r.Contains(payload.DeliveryDetails.ResponseBody, "failed:")
}

// When nobody could be served and the refusal is permanent, the job fails.
func TestEmailSender_AllPermanentRefusalsFail(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	sender := &scriptedEmailSender{fn: func(string) error {
		return &textproto.Error{Code: 550, Msg: "5.1.1 No such user"}
	}}

	payload, jctx := newRetryHarness(t, sender, retryAlice, retryBob)

	err := (&EmailSender{}).Send(t.Context(), jctx, payload)
	r.Error(err)
	r.False(jobdef.IsRetryable(err))
	r.Len(sender.attempts, 2)
}

func TestMarkDeliveredIsIdempotent(t *testing.T) {
	t.Parallel()

	payload := &Payload{}
	done := map[string]bool{}

	markDelivered(payload, done, " Alice@Acme.example ")
	markDelivered(payload, done, "alice@acme.example")

	require.Equal(t, []string{retryAlice}, payload.DeliveredRecipients)
}

// Alice is refused (5xx) while bob is rate limited; on the retry bob is refused
// (5xx) too. Nobody was served in the whole chain, so the job fails instead of
// ending as a success.
func TestEmailSender_AbandonedAcrossChainIsNotServed(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	sender := &scriptedEmailSender{}
	permanent := &textproto.Error{Code: 550, Msg: "5.1.1 No such user"}

	sender.fn = func(to string) error {
		if to == retryAlice {
			return permanent
		}

		return rateLimited()
	}

	first, jctx := newRetryHarness(t, sender, retryAlice, retryBob)
	err := (&EmailSender{}).Send(t.Context(), jctx, first)
	r.True(jobdef.IsRetryable(err))
	r.Equal([]string{retryAlice}, first.AbandonedRecipients)

	sender.fn = func(string) error { return permanent }

	second, jctx := newRetryHarness(t, sender, retryAlice, retryBob)
	second.DeliveredRecipients = first.DeliveredRecipients
	second.AbandonedRecipients = first.AbandonedRecipients

	err = (&EmailSender{}).Send(t.Context(), jctx, second)
	r.Error(err)
	r.False(jobdef.IsRetryable(err))
	r.Empty(sender.accepted)
}
