package backend

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/fclairamb/solidping/server/internal/agents"
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checkssh"
	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel"
	"github.com/fclairamb/solidping/server/internal/integrations/tunnel"
	"github.com/fclairamb/solidping/server/internal/secretref"
)

// buildTunnelConfig turns a dispatched tunnel block into a ready-to-dial SSH
// config: unseal the region-sealed envelope with the agent's identity, merge the
// secrets over the SSH check's public config, and validate credential presence.
// It is the agent-side twin of the server's sshtunnel.LoadConfig, minus the DB
// lookup (the server already re-asserted eligibility at claim time) — the agent
// only ever sees the sealed blob, never config_private.
//
// allowEnv is this agent's own `${env:}` allowlist (its SP_CHECK_ENV_ALLOWLIST);
// nil denies every `${env:}` reference.
func buildTunnelConfig(
	ctx context.Context, identities []string, block *agents.AgentJobTunnel, allowEnv secretref.EnvAllowFunc,
) (*checkssh.SSHConfig, error) {
	merged, err := unsealTunnelBlock(ctx, identities, block, checkerdef.CheckTypeSSH)
	if err != nil {
		return nil, err
	}

	// Materialize secret references before the config becomes an SSH dial
	// (spec 2026-09-11-03, audit item 5). Without this the bastion path was the
	// one place a reference still reached a remote endpoint VERBATIM: a
	// `${env:}`/`${param:}` in the bastion's public config went straight into
	// SSHConfig.Password and was offered to the server as a literal.
	//
	// ExecutionResolver resolves `${env:}` from this process's environment and
	// refuses anything else, so a `${param:}` here fails loudly with the same
	// "unresolved secret reference" the rest of the pipeline produces — which
	// the caller turns into a tunnel_failed error result — rather than dialing
	// with the literal. `${param:}` is not supported in a bastion config: the
	// tunnel block is resolved from a check row on a path that holds no
	// parameter store.
	resolved, _, refErr := secretref.ResolveConfig(ctx, merged, secretref.ExecutionResolver(allowEnv))
	if refErr != nil {
		return nil, refErr
	}

	cfg := &checkssh.SSHConfig{}
	if err := cfg.FromMap(resolved); err != nil {
		return nil, err
	}

	if cfg.Username == "" || (cfg.Password == "" && cfg.PrivateKey == "") {
		return nil, ErrTunnelNoCredentials
	}

	return cfg, nil
}

// unsealTunnelBlock opens a tunnel block's sealed envelope with the agent's
// identities and merges the secrets over its public config. The secrets are
// bound to the tunnel check's own target (spec 2026-11-11-01).
func unsealTunnelBlock(
	ctx context.Context, identities []string, block *agents.AgentJobTunnel, checkType checkerdef.CheckType,
) (map[string]any, error) {
	if block.ConfigSealed == nil || *block.ConfigSealed == "" {
		return block.Config, nil
	}

	secrets, err := credentials.UnsealWithIdentities(*block.ConfigSealed, identities...)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrTunnelSealedForOthers, err)
	}

	secrets, err = openBoundSecrets(ctx, slog.Default(), block.CheckUID, string(checkType),
		*block.ConfigSealed, block.Config, secrets)
	if err != nil {
		return nil, err
	}

	return credentials.MergeConfig(block.Config, secrets), nil
}

// buildTunnelHop turns one dispatched hop into a ready-to-dial hop config,
// dispatching on its type (empty reads as ssh, the single-block legacy form).
func buildTunnelHop(
	ctx context.Context, identities []string, block *agents.AgentJobTunnel, allowEnv secretref.EnvAllowFunc,
) (tunnel.HopConfig, error) {
	switch block.Type {
	case "", string(checkerdef.CheckTypeSSH):
		cfg, err := buildTunnelConfig(ctx, identities, block, allowEnv)
		if err != nil {
			return tunnel.HopConfig{}, err
		}

		return tunnel.HopConfig{UID: block.CheckUID, Type: checkerdef.CheckTypeSSH, SSH: cfg}, nil
	case string(checkerdef.CheckTypeSOCKS5):
		merged, err := unsealTunnelBlock(ctx, identities, block, checkerdef.CheckTypeSOCKS5)
		if err != nil {
			return tunnel.HopConfig{}, err
		}

		cfg, err := tunnel.SOCKS5ConfigFrom(ctx, merged, allowEnv)
		if err != nil {
			return tunnel.HopConfig{}, err
		}

		return tunnel.HopConfig{UID: block.CheckUID, Type: checkerdef.CheckTypeSOCKS5, SOCKS5: cfg}, nil
	default:
		return tunnel.HopConfig{}, fmt.Errorf("%w: %s is %q", tunnel.ErrNotTunnelCheck, block.CheckUID, block.Type)
	}
}

// buildTunnelHops builds the whole route of a dispatched job, in dial order.
// A server that only sent the legacy single block (or an ssh single hop) is
// handled the same way.
func buildTunnelHops(
	ctx context.Context, identities []string, wireJob *agents.AgentJob, allowEnv secretref.EnvAllowFunc,
) ([]tunnel.HopConfig, error) {
	blocks := wireJob.TunnelHops
	if len(blocks) == 0 && wireJob.Tunnel != nil {
		blocks = []agents.AgentJobTunnel{*wireJob.Tunnel}
	}

	hops := make([]tunnel.HopConfig, 0, len(blocks))

	for i := range blocks {
		hop, err := buildTunnelHop(ctx, identities, &blocks[i], allowEnv)
		if err != nil {
			if len(blocks) > 1 {
				return nil, &tunnel.HopError{
					Position: i + 1, Total: len(blocks), UID: blocks[i].CheckUID, Type: blocks[i].Type, Err: err,
				}
			}

			return nil, err
		}

		hops = append(hops, hop)
	}

	return hops, nil
}

// armJobTunnel unseals and registers the tunnel route a dispatched job carries
// (a no-op for an untunneled job). It returns false when the route cannot be
// built: the job then gets an error result and must not run.
func (b *WSBackend) armJobTunnel(ctx context.Context, job *models.CheckJob, wireJob *agents.AgentJob) bool {
	if wireJob.Tunnel == nil && len(wireJob.TunnelHops) == 0 {
		return true
	}

	hops, err := buildTunnelHops(ctx, b.unsealIdentities(), wireJob, b.envRefAllow)
	if err != nil {
		b.logger.WarnContext(ctx, "tunnel not available on this agent",
			"check_uid", job.CheckUID, "error", err)
		b.submitTunnelError(ctx, job, err)

		return false
	}

	// Keyed like the resolver looks it up: the job's own reference, which is
	// the innermost (last) hop.
	tunnelUID, ok := checkerdef.TunnelCheckUIDFrom(job.Config)
	if !ok {
		tunnelUID = hops[len(hops)-1].UID
	}

	b.registerTunnel(tunnelUID, hops)

	return true
}

// submitTunnelError reports an unbuildable tunnel block as an error result so
// the check's history shows the actionable message (and the tunnel_failed
// marker) instead of the check silently never running. Mirrors submitSealError.
func (b *WSBackend) submitTunnelError(ctx context.Context, job *models.CheckJob, cause error) {
	_, _ = b.request(ctx, &agents.ClientFrame{
		Type:     agents.MsgTypeResult,
		JobUID:   job.UID,
		Status:   int(models.ResultStatusError),
		Duration: 0,
		Output: map[string]any{
			checkerdef.OutputKeyError:        "tunnel failed: " + cause.Error(),
			checkerdef.OutputKeyTunnelFailed: true,
		},
	})
}

// registerTunnel stores (or refreshes) the unsealed route behind a tunnel
// check, bumping its reference count. Multiple claimed jobs may share one.
func (b *WSBackend) registerTunnel(checkUID string, hops []tunnel.HopConfig) {
	b.tunnelMu.Lock()
	defer b.tunnelMu.Unlock()

	if entry, ok := b.tunnels[checkUID]; ok {
		entry.hops = hops
		entry.refs++

		return
	}

	b.tunnels[checkUID] = &tunnelSnapshot{hops: hops, refs: 1}
}

// unregisterTunnel drops one reference to a tunnel snapshot, deleting the
// plaintext once no claimed job references it. A no-op for an unknown key (a
// job dropped for a missing block never registered anything).
func (b *WSBackend) unregisterTunnel(checkUID string) {
	b.tunnelMu.Lock()
	defer b.tunnelMu.Unlock()

	entry, ok := b.tunnels[checkUID]
	if !ok {
		return
	}

	entry.refs--
	if entry.refs <= 0 {
		delete(b.tunnels, checkUID)
	}
}

// lookupTunnel returns the unsealed route behind a tunnel check, if present.
func (b *WSBackend) lookupTunnel(checkUID string) ([]tunnel.HopConfig, bool) {
	b.tunnelMu.Lock()
	defer b.tunnelMu.Unlock()

	entry, ok := b.tunnels[checkUID]
	if !ok {
		return nil, false
	}

	return entry.hops, true
}

// ResolveTunnel is the agent-side tunnel.Resolver (wired into
// tunnel.ResolverFunc at agent startup). It looks up the unsealed route for the
// tunnel check and dials a fresh chain through it — the exact
// dial/handshake/host-key/classification machinery the server path uses. A
// missing snapshot yields decision 7's clearer error, wrapped as a tunnel
// *Error so the worker still classifies the execution as a tunnel failure.
//
// orgUID is ignored: an agent is single-org and single-region, and the tunnel
// check UID is unique within it.
func (b *WSBackend) ResolveTunnel(ctx context.Context, _, tunnelCheckUID string) (*tunnel.Chain, error) {
	hops, ok := b.lookupTunnel(tunnelCheckUID)
	if !ok || len(hops) == 0 {
		return nil, &sshtunnel.Error{Op: "resolve", Err: sshtunnel.ErrNotAvailableOnAgent}
	}

	return tunnel.DialChain(ctx, hops)
}
