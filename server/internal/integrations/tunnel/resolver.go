package tunnel

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	"github.com/fclairamb/solidping/server/internal/checkers/checksocks5"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/integrations/sshtunnel"
	"github.com/fclairamb/solidping/server/internal/secretref"
)

// Resolver turns (org, tunnel check uid) into an established chain. Callers
// MUST close the returned chain.
//
// Each execution resolves and dials its own fresh chain (no pooling): the
// dependency is config-level, so a disabled or paused tunnel check still
// works as a tunnel.
type Resolver func(ctx context.Context, orgUID, tunnelCheckUID string) (*Chain, error)

// activeResolver holds the active resolver, wired once at startup (server: the DB
// resolver; agent: the dispatched-hops resolver). Tests prefer WithResolver.
//
//nolint:gochecknoglobals // Mirrors sshtunnel.ResolverFunc.
var activeResolver atomic.Pointer[Resolver]

// SetResolver installs the active resolver, once per server or agent at startup.
// Atomic: a test process builds several servers while checks of another one
// run (issue #1188).
func SetResolver(resolver Resolver) {
	activeResolver.Store(&resolver)
}

// ResolverFunc returns the active resolver, nil when none is wired.
func ResolverFunc() Resolver {
	if resolver := activeResolver.Load(); resolver != nil {
		return *resolver
	}

	return nil
}

type resolverCtxKeyType struct{}

//nolint:gochecknoglobals // sentinel value for a context key
var resolverCtxKey = resolverCtxKeyType{}

// WithResolver returns a context carrying a resolver that takes precedence over
// ResolverFunc.
func WithResolver(ctx context.Context, resolver Resolver) context.Context {
	return context.WithValue(ctx, resolverCtxKey, resolver)
}

// ResolverFrom returns the per-context resolver if set, otherwise ResolverFunc.
func ResolverFrom(ctx context.Context) Resolver {
	if resolver, ok := ctx.Value(resolverCtxKey).(Resolver); ok && resolver != nil {
		return resolver
	}

	return ResolverFunc()
}

// CarryResolver copies a per-context resolver override from src onto dst: the
// worker detaches its execution context from the job context, which drops
// every value.
func CarryResolver(src, dst context.Context) context.Context {
	if resolver, ok := src.Value(resolverCtxKey).(Resolver); ok && resolver != nil {
		return WithResolver(dst, resolver)
	}

	return dst
}

// Resolve establishes the chain behind tunnelCheckUID with the resolver active
// for ctx.
func Resolve(ctx context.Context, orgUID, tunnelCheckUID string) (*Chain, error) {
	resolver := ResolverFrom(ctx)
	if resolver == nil {
		return nil, &Error{Op: "resolve", Err: ErrNotConfigured}
	}

	return resolver(ctx, orgUID, tunnelCheckUID)
}

// NewResolver builds the server-side resolver: walk the chain from the DB,
// load and validate every hop, then dial it. allowEnv is the operator
// allowlist `${env:}` references in a hop's config must pass.
func NewResolver(
	loader sshtunnel.CheckLoader, creds sshtunnel.Decryptor, allowEnv secretref.EnvAllowFunc,
) Resolver {
	return func(ctx context.Context, orgUID, tunnelCheckUID string) (*Chain, error) {
		hops, err := LoadChain(ctx, loader, creds, allowEnv, orgUID, tunnelCheckUID)
		if err != nil {
			return nil, err
		}

		return DialChain(ctx, hops)
	}
}

// LoadChain walks the chain behind tunnelCheckUID and returns its hops in dial
// order, every hop validated and decrypted. A hop that cannot be used yields a
// *HopError naming it; a loop or an over-long chain an *Error.
func LoadChain(
	ctx context.Context, loader sshtunnel.CheckLoader, creds sshtunnel.Decryptor, allowEnv secretref.EnvAllowFunc,
	orgUID, tunnelCheckUID string,
) ([]HopConfig, error) {
	checks := map[string]*models.Check{}

	var loadErr error

	uids, err := WalkChain(tunnelCheckUID, nil, func(uid string) (string, error) {
		check, getErr := loader.GetCheck(ctx, orgUID, uid)
		if getErr != nil || check == nil {
			loadErr = &sshtunnel.Error{Op: opLoad, Err: fmt.Errorf("%w: %s", sshtunnel.ErrCheckNotFound, uid)}

			return "", loadErr
		}

		if !IsTunnelType(check.Type) {
			loadErr = &Error{Op: opLoad, Err: fmt.Errorf("%w: %s is %q", ErrNotTunnelCheck, uid, check.Type)}

			return "", loadErr
		}

		checks[uid] = check
		parent, _ := checkerdef.TunnelCheckUIDFrom(check.Config)

		return parent, nil
	})
	if err != nil {
		if loadErr != nil {
			return nil, loadErr
		}

		return nil, &Error{Op: "resolve", Err: err}
	}

	hops := make([]HopConfig, 0, len(uids))

	for i, uid := range uids {
		hop, hopErr := LoadHop(ctx, creds, allowEnv, checks[uid])
		if hopErr != nil {
			return nil, &HopError{Position: i + 1, Total: len(uids), UID: uid, Type: checks[uid].Type, Err: hopErr}
		}

		hops = append(hops, hop)
	}

	return hops, nil
}

// LoadHop validates and decrypts one tunnel check row into a hop config.
func LoadHop(
	ctx context.Context, creds sshtunnel.Decryptor, allowEnv secretref.EnvAllowFunc, check *models.Check,
) (HopConfig, error) {
	switch check.Type {
	case string(checkerdef.CheckTypeSSH):
		cfg, err := sshtunnel.ConfigFromCheck(ctx, creds, allowEnv, check)
		if err != nil {
			return HopConfig{}, err
		}

		return HopConfig{UID: check.UID, Type: checkerdef.CheckTypeSSH, SSH: cfg}, nil
	case string(checkerdef.CheckTypeSOCKS5):
		effective, err := sshtunnel.EffectiveConfig(ctx, creds, check)
		if err != nil {
			return HopConfig{}, &Error{Op: "credentials", Err: fmt.Errorf(
				"cannot decrypt the socks5 check credentials: %w", err)}
		}

		cfg, err := SOCKS5ConfigFrom(ctx, effective, allowEnv)
		if err != nil {
			return HopConfig{}, err
		}

		return HopConfig{UID: check.UID, Type: checkerdef.CheckTypeSOCKS5, SOCKS5: cfg}, nil
	default:
		return HopConfig{}, &Error{Op: opLoad, Err: fmt.Errorf("%w: %s is %q", ErrNotTunnelCheck, check.UID, check.Type)}
	}
}

// SOCKS5ConfigFrom materializes `${env:}` references (anything else fails
// loudly rather than reaching the proxy as a literal) and parses and validates
// a socks5 hop's merged config. Shared by the server and the agent.
func SOCKS5ConfigFrom(
	ctx context.Context, merged map[string]any, allowEnv secretref.EnvAllowFunc,
) (*checksocks5.SOCKS5Config, error) {
	resolved, _, refErr := secretref.ResolveConfig(ctx, merged, secretref.ExecutionResolver(allowEnv))
	if refErr != nil {
		return nil, &Error{Op: opLoad, Err: refErr}
	}

	cfg := &checksocks5.SOCKS5Config{}
	if err := cfg.FromMap(resolved); err != nil {
		return nil, &Error{Op: opLoad, Err: err}
	}

	if err := cfg.Validate(); err != nil {
		return nil, &Error{Op: opLoad, Err: err}
	}

	return cfg, nil
}
