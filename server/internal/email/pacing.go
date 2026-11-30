package email

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// ErrSendDeferred is returned when the process-wide send rate leaves no token
// within maxSendTokenWait. The send was not attempted: the email job defers
// itself (no retry consumed) instead of holding its worker slot.
var ErrSendDeferred = errors.New("SMTP send rate limit reached, send deferred")

// maxSendTokenWait bounds how long one send waits for a rate token.
const maxSendTokenWait = 5 * time.Second

// sendPacer is a token bucket over SMTP sends (one token per connection). The
// burst is 1, so no sliding one-second window ever holds more than the
// configured rate: relays that cap connections per second per IP drop the
// excess without an SMTP reply.
type sendPacer struct {
	mu      sync.Mutex
	limiter *rate.Limiter
	perSec  int
	maxWait time.Duration
}

func newSendPacer(maxWait time.Duration) *sendPacer {
	return &sendPacer{maxWait: maxWait}
}

// reserve takes a token at now and returns how long the caller must wait
// before sending. perSecond <= 0 means unlimited. When the wait would exceed
// maxWait the token is given back and ErrSendDeferred returned. A changed rate
// (a saved setting) applies from the next call.
func (p *sendPacer) reserve(now time.Time, perSecond int) (time.Duration, *rate.Reservation, error) {
	if perSecond <= 0 {
		return 0, nil, nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.limiter == nil {
		p.limiter = rate.NewLimiter(rate.Limit(perSecond), 1)
		p.perSec = perSecond
	} else if p.perSec != perSecond {
		p.limiter.SetLimitAt(now, rate.Limit(perSecond))
		p.perSec = perSecond
	}

	res := p.limiter.ReserveN(now, 1)
	if !res.OK() {
		return 0, nil, ErrSendDeferred
	}

	delay := res.DelayFrom(now)
	if delay > p.maxWait {
		res.CancelAt(now)

		return 0, nil, ErrSendDeferred
	}

	return delay, res, nil
}

// wait blocks until a send token is available, ctx ends, or the wait would
// exceed maxWait (ErrSendDeferred).
func (p *sendPacer) wait(ctx context.Context, perSecond int) error {
	delay, res, err := p.reserve(time.Now(), perSecond)
	if err != nil || delay <= 0 {
		return err
	}

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		res.Cancel()

		return fmt.Errorf("waiting for an SMTP send token: %w", ctx.Err())
	}
}

// sendRate is the process-wide pacer shared by every sender, including the
// per-send copies a dynamic sender builds.
//
//nolint:gochecknoglobals // process-wide by design
var sendRate = newSendPacer(maxSendTokenWait)
