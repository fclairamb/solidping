package checkworker

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkworker/backend"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

// A broker check keeps its connection between runs (spec 2026-12-13-07): an
// `mqtt` check with `shareConnection`, through which `mqtt-listen` checks
// listen. The backend says so on the claimed job (KeepsConnection, with the
// listening checks); a job claimed by a deported agent never carries it, and
// the check then runs like any other, on a connection of its own.

// minBrokerIdleLimit is the shortest time a kept connection survives without
// a run, however short the period of its check.
const minBrokerIdleLimit = time.Minute

// keptConnectionsReleaseTimeout bounds the database write of a stopping worker.
const keptConnectionsReleaseTimeout = 5 * time.Second

// outputKeyConnectionReused is the key a broker check's run reports whether it
// found its kept connection under.
const outputKeyConnectionReused = "connectionReused"

// brokerShareFor returns the share of a broker check's run, nil for any other
// job. storedConfig is the config before its references were resolved: the
// fingerprint is taken from it and from the resolved parameters, never from
// the generated values of one run, so that only a change of settings makes
// the next run open a new connection.
func (r *CheckWorker) brokerShareFor(
	checkJob *models.CheckJob, storedConfig map[string]any,
) *checkerdef.BrokerShare {
	if !checkJob.KeepsConnection {
		return nil
	}

	idleLimit := 2 * time.Duration(checkJob.Period)
	if idleLimit < minBrokerIdleLimit {
		idleLimit = minBrokerIdleLimit
	}

	_, tunneled := checkerdef.TunnelCheckUIDFrom(checkJob.Config)

	return &checkerdef.BrokerShare{
		Key:            checkerdef.PinnedKey(r.getWorker().UID, checkJob.CheckUID),
		Listeners:      checkJob.BrokerListeners,
		IdleLimit:      idleLimit,
		ClientIDPrefix: r.getWorker().Slug,
		Fingerprint:    brokerFingerprint(storedConfig, checkJob.ParamOverlay),
		Tunneled:       tunneled,
	}
}

// brokerFingerprint stands for the settings a kept connection was opened
// with. encoding/json sorts map keys, so equal settings give equal prints.
func brokerFingerprint(storedConfig, paramOverlay map[string]any) string {
	encoded, err := json.Marshal([]any{storedConfig, paramOverlay})
	if err != nil {
		// Never equal to a previous print: the run opens a new connection.
		return time.Now().Format(time.RFC3339Nano)
	}

	sum := sha256.Sum256(encoded)

	return hex.EncodeToString(sum[:])
}

// setupJobTunnel is setupTunnel for a job that may keep its connection. A
// tunneled broker check whose kept connection is usable needs no new tunnel:
// the connection owns the one it was opened through. Otherwise the tunnel
// opened here is offered to the run, which adopts it when it keeps the
// connection it opens through it.
func (r *CheckWorker) setupJobTunnel(
	ctx context.Context, checkJob *models.CheckJob, share *checkerdef.BrokerShare,
) (*activeTunnel, error) {
	if share == nil || !share.Tunneled {
		return r.setupTunnel(ctx, checkJob)
	}

	if checkerdef.PinnedConnUsable(share.Key, share.Fingerprint) {
		return nil, nil //nolint:nilnil // no tunnel to open: the kept connection has its own
	}

	// Closed before the new tunnel opens, so a bastion that allows one session
	// per key is not refused by the session the lost connection still holds.
	checkerdef.UnpinConn(share.Key)

	active, err := r.setupTunnel(ctx, checkJob)
	if err == nil && active != nil {
		share.OfferTunnel(active.close)
	}

	return active, err
}

// closeJobTunnel closes the tunnel of a finished run, unless the run kept a
// connection that goes through it.
func closeJobTunnel(active *activeTunnel, share *checkerdef.BrokerShare) {
	if share.TunnelAdopted() {
		return
	}

	active.close()
}

// attachBrokerOutcome completes the submit request of a broker check's run
// with the signals of its listening checks and whether its connection is
// kept, which is what makes the next run of the check stay on this worker.
func attachBrokerOutcome(req *backend.SubmitResultRequest, share *checkerdef.BrokerShare) {
	if share == nil {
		return
	}

	req.Signals = share.Signals()
	req.KeepsConnection = checkerdef.PinnedConnAlive(share.Key)

	if reused, reported := req.Output[outputKeyConnectionReused].(bool); reported && !reused && req.KeepsConnection {
		prommetrics.RecordBrokerConnectionOpened()
	}

	prommetrics.SetBrokerConnections(checkerdef.PinnedConnCount())
}

// releaseKeptConnections is the worker's last word on its broker checks: it
// closes the connections it keeps and frees their jobs, so another worker
// takes them at their next run instead of after the lease margin.
//
// ctx is the worker's own, already canceled when it stops: the release runs
// on a short deadline of its own.
func (r *CheckWorker) releaseKeptConnections(ctx context.Context) {
	worker := r.getWorker()
	if worker == nil {
		return
	}

	if checkerdef.UnpinOwner(worker.UID) == 0 {
		return
	}

	releaser, ok := r.backend.(backend.StickyJobReleaser)
	if !ok {
		return
	}

	releaseCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), keptConnectionsReleaseTimeout)
	defer cancel()

	if _, err := releaser.ReleaseStickyJobs(releaseCtx, worker.UID); err != nil {
		r.logger.WarnContext(releaseCtx, "Failed to free the jobs of the broker checks of a stopping worker", "error", err)
	}
}
