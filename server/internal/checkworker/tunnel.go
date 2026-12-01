package checkworker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/egress"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/prommetrics"
)

const microsPerMilli = 1000.0

// activeTunnel is the per-execution state of a tunneled check: the chain of
// hops the checker probes through (one SSH bastion or SOCKS5 proxy, or
// several chained), torn down afterwards, and how long establishing the whole
// chain took.
//
// A nil *activeTunnel means "this check is not tunneled" and every method below
// is a no-op on it, so executeJob's untunneled path stays free of branches.
type activeTunnel struct {
	checkUID string
	chain    *tunnel.Chain
	setup    time.Duration
}

// setupTunnel establishes the tunnel for a job that references one, or returns
// (nil, nil) for the overwhelmingly common untunneled job.
//
// Passive check types never reach here — executeJob dispatches them earlier —
// which is correct: they make no outbound request, so there is nothing to
// tunnel.
func (r *CheckWorker) setupTunnel(ctx context.Context, checkJob *models.CheckJob) (*activeTunnel, error) {
	tunnelCheckUID, ok := checkerdef.TunnelCheckUIDFrom(checkJob.Config)
	if !ok {
		return nil, nil //nolint:nilnil // (nil, nil) is "not tunneled", the documented common case
	}

	start := time.Now()
	chain, err := tunnel.Resolve(ctx, checkJob.OrganizationUID, tunnelCheckUID)
	elapsed := time.Since(start)

	// The failed tunnel is still reported with its setup cost — how long a
	// broken bastion took to fail is exactly what an operator wants to see.
	active := &activeTunnel{checkUID: tunnelCheckUID, setup: elapsed}

	if err != nil {
		return active, err
	}

	active.chain = chain

	return active, nil
}

// dialer is what the checker probes through.
func (t *activeTunnel) dialer() checkerdef.ContextDialer {
	return t.chain
}

// close tears the hops down, innermost first. v1 dials per execution by
// design; pooling is a follow-up.
func (t *activeTunnel) close() {
	if t == nil || t.chain == nil {
		return
	}

	_ = t.chain.Close()
}

// annotate records tunnel_setup_ms (the whole chain) on a successful
// execution's metrics, the hop count of a chained tunnel, and re-labels a
// result whose real cause was a hop refusing to forward (as opposed to the
// target refusing the connection, which the checker already reports correctly
// and which must stay a plain target failure).
func (t *activeTunnel) annotate(result *checkerdef.Result) {
	if t == nil || result == nil {
		return
	}

	if result.Metrics == nil {
		result.Metrics = map[string]any{}
	}

	result.Metrics[checkerdef.MetricKeyTunnelSetupMs] = float64(t.setup.Microseconds()) / microsPerMilli

	if t.chain == nil {
		return
	}

	if hops := t.chain.Len(); hops > 1 {
		if result.Output == nil {
			result.Output = map[string]any{}
		}

		result.Output[checkerdef.OutputKeyTunnelHops] = hops
	}

	if forwardErr := t.chain.TunnelFailure(); forwardErr != nil && result.Status != checkerdef.StatusUp {
		result.Status = checkerdef.StatusError
		result.Output = tunnelFailureOutput(t.checkUID, forwardErr, result.Output)
	}
}

// saveTunnelFailureResult writes the distinct result for a check whose tunnel
// could not be established. It is deliberately different from a target failure:
// the output carries a `tunnel_failed` marker plus the referenced tunnel check
// (and, on a chain, the hop that broke), so an operator (and, later,
// dependency-aware alert suppression) can tell "the bastion is broken" from
// "the service behind it is down".
func (r *CheckWorker) saveTunnelFailureResult(
	ctx context.Context, checkJob *models.CheckJob, tunnelErr error, active *activeTunnel,
	egressDenials *egress.Recorder,
) error {
	saveCtx := ctx //nolint:contextcheck // Conditional context assignment mirrors saveErrorResult
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		saveCtx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
	}

	metrics := map[string]any{}
	tunnelCheckUID := ""

	if active != nil {
		metrics[checkerdef.MetricKeyTunnelSetupMs] = float64(active.setup.Microseconds()) / microsPerMilli
		tunnelCheckUID = active.checkUID
	}

	result := checkerdef.Result{
		Status:  checkerdef.StatusError,
		Metrics: metrics,
		Output:  tunnelFailureOutput(tunnelCheckUID, tunnelErr, nil),
	}

	// A bastion the egress policy refused reads like every other refusal
	// (message, egress_denied marker), keeping its tunnel_failed marker.
	r.applyEgressDenial(ctx, checkJob, &result, egressDenials)

	region := ""
	if checkJob.Region != nil {
		region = *checkJob.Region
	}

	prommetrics.RecordExecution(checkJob.Type, result.Status.String(), region, checkJob.OrganizationUID, 0)

	return r.backend.SubmitResult(
		saveCtx, checkJob, r.getWorker().UID, r.buildSubmitRequest(checkJob, result, time.Now()),
	)
}

// tunnelFailureOutput builds the result output for a tunnel failure, preserving
// whatever diagnostic keys the checker had already produced. On a multi-hop
// chain it names the hop that failed.
func tunnelFailureOutput(tunnelCheckUID string, err error, base map[string]any) map[string]any {
	output := make(map[string]any, len(base)+6)
	for key, value := range base {
		output[key] = value
	}

	output[checkerdef.OutputKeyError] = fmt.Sprintf("tunnel failed: %v", err)
	output[checkerdef.OutputKeyTunnelFailed] = true

	if tunnelCheckUID != "" {
		output[checkerdef.TunnelCheckUIDConfigKey] = tunnelCheckUID
	}

	var hopErr *tunnel.HopError
	if errors.As(err, &hopErr) && hopErr.Total > 1 {
		output[checkerdef.OutputKeyTunnelHops] = hopErr.Total
		output[checkerdef.OutputKeyTunnelFailedHop] = hopErr.Position
		output[checkerdef.OutputKeyTunnelFailedCheckUID] = hopErr.UID
		output[checkerdef.OutputKeyTunnelFailedCheckType] = hopErr.Type
	}

	return output
}
