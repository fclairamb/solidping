package config

import (
	"context"
	"log/slog"
	"slices"
	"sync/atomic"
	"time"
)

// PolicyRefreshTTL is how long a published policy snapshot is trusted before
// it is re-resolved in the background, so the other instances of a
// multi-instance deployment catch up with a change saved on one of them.
const PolicyRefreshTTL = SSOConfigRefreshTTL

const policyReloadTimeout = 10 * time.Second

// PolicySnapshot is the runtime-changeable check type and integration policy:
// the four checkers.* / integrations.* allow and deny lists. It is immutable
// once published.
type PolicySnapshot struct {
	CheckersEnabled      []string
	CheckersDisabled     []string
	IntegrationsEnabled  []string
	IntegrationsDisabled []string
}

// IntegrationTypeAllowed applies the allow/deny semantics to a connection type:
// a non-empty allowlist restricts to its members, the denylist is removed after.
func (p *PolicySnapshot) IntegrationTypeAllowed(connType string) bool {
	if len(p.IntegrationsEnabled) > 0 && !slices.Contains(p.IntegrationsEnabled, connType) {
		return false
	}

	return !slices.Contains(p.IntegrationsDisabled, connType)
}

// DisabledIntegrationTypes returns, out of known, the types the policy forbids.
func (p *PolicySnapshot) DisabledIntegrationTypes(known []string) []string {
	out := []string{}

	for _, t := range known {
		if !p.IntegrationTypeAllowed(t) {
			out = append(out, t)
		}
	}

	return out
}

// PolicyReloader re-resolves the policy from its sources.
type PolicyReloader func(ctx context.Context) (*PolicySnapshot, error)

type policyReload struct {
	ctx context.Context //nolint:containedctx // detached base context of the background refresh
	fn  PolicyReloader
}

type policyState struct {
	base      PolicySnapshot
	current   atomic.Pointer[PolicySnapshot]
	loadedAt  atomic.Int64
	reloader  atomic.Pointer[policyReload]
	reloading atomic.Bool
}

// PolicyFields copies the policy part of the boot struct.
func (c *Config) PolicyFields() PolicySnapshot {
	return PolicySnapshot{
		CheckersEnabled:      slices.Clone(c.Checkers.Enabled),
		CheckersDisabled:     slices.Clone(c.Checkers.Disabled),
		IntegrationsEnabled:  slices.Clone(c.Integrations.Enabled),
		IntegrationsDisabled: slices.Clone(c.Integrations.Disabled),
	}
}

// ApplyPolicy writes snapshot into the policy fields of c (scratch configs).
func (c *Config) ApplyPolicy(snapshot *PolicySnapshot) {
	c.Checkers.Enabled = slices.Clone(snapshot.CheckersEnabled)
	c.Checkers.Disabled = slices.Clone(snapshot.CheckersDisabled)
	c.Integrations.Enabled = slices.Clone(snapshot.IntegrationsEnabled)
	c.Integrations.Disabled = slices.Clone(snapshot.IntegrationsDisabled)
}

// EnableLivePolicy switches c to the live policy snapshot, capturing the
// current fields as the startup base. Call it before c is shared between
// goroutines. Calling it again is a no-op.
func (c *Config) EnableLivePolicy() {
	if c.policy != nil {
		return
	}

	c.policy = &policyState{base: c.PolicyFields()}
}

// PolicyBase returns the startup policy captured by EnableLivePolicy, or the
// current fields when the live policy is off.
func (c *Config) PolicyBase() PolicySnapshot {
	if c.policy == nil {
		return c.PolicyFields()
	}

	return c.policy.base
}

// PublishPolicy atomically replaces the live snapshot. No-op until
// EnableLivePolicy ran.
func (c *Config) PublishPolicy(snapshot *PolicySnapshot) {
	if c.policy == nil || snapshot == nil {
		return
	}

	c.policy.current.Store(snapshot)
	c.policy.loadedAt.Store(time.Now().UnixNano())
}

// SetPolicyReloader installs the function the TTL refresh calls. Nil disables it.
func (c *Config) SetPolicyReloader(ctx context.Context, reload PolicyReloader) {
	if c.policy == nil {
		return
	}

	if reload == nil {
		c.policy.reloader.Store(nil)

		return
	}

	c.policy.reloader.Store(&policyReload{ctx: context.WithoutCancel(ctx), fn: reload})
}

// Policy returns the policy every enforcement point must read. With the live
// policy enabled it is the last published snapshot, refreshed in the
// background once older than PolicyRefreshTTL; otherwise a copy of the fields.
// The result is read-only.
func (c *Config) Policy() *PolicySnapshot {
	state := c.policy
	if state == nil {
		fields := c.PolicyFields()

		return &fields
	}

	snapshot := state.current.Load()
	if snapshot == nil {
		fields := c.PolicyFields()

		return &fields
	}

	if time.Since(time.Unix(0, state.loadedAt.Load())) > PolicyRefreshTTL {
		reload := state.reloader.Load()
		if reload != nil && state.reloading.CompareAndSwap(false, true) {
			go c.reloadPolicy(reload.ctx, reload.fn)
		}
	}

	return snapshot
}

func (c *Config) reloadPolicy(ctx context.Context, reload PolicyReloader) {
	state := c.policy
	defer state.reloading.Store(false)

	ctx, cancel := context.WithTimeout(ctx, policyReloadTimeout)
	defer cancel()

	snapshot, err := reload(ctx)
	if err != nil {
		state.loadedAt.Store(time.Now().UnixNano())
		slog.WarnContext(ctx, "Failed to refresh the check type / integration policy, keeping the previous one",
			"error", err)

		return
	}

	c.PublishPolicy(snapshot)
}

// IntegrationTypeAllowed reports whether the live policy lets connections of
// connType be created and send. A nil config allows everything.
func (c *Config) IntegrationTypeAllowed(connType string) bool {
	if c == nil {
		return true
	}

	return c.Policy().IntegrationTypeAllowed(connType)
}
