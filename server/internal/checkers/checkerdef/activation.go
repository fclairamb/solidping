package checkerdef

import (
	"slices"
	"sync/atomic"

	"github.com/fclairamb/solidping/server/internal/config"
)

// ActivationResolver determines which check types are enabled based on server config and org overrides.
type ActivationResolver struct {
	serverEnabled  map[CheckType]bool
	deploymentMode string
	// localSocketOnServer: this server's own workers may dial a Unix socket
	// (a non-empty checkers.unix_socket_paths, and not SaaS). The paths are
	// never exposed.
	localSocketOnServer bool

	// live, when set, re-reads the enabled/disabled lists from the runtime
	// policy (spec 2026-12-12-06) instead of the frozen serverEnabled.
	live      *config.Config
	baseCfg   config.CheckersConfig
	liveCache atomic.Pointer[liveEnabled]
}

// liveEnabled is the enabled set resolved for one policy snapshot.
type liveEnabled struct {
	snapshot *config.PolicySnapshot
	enabled  map[CheckType]bool
}

// NewActivationResolver creates a resolver from the server-level checkers
// configuration. deploymentMode is config.Config.Deployment.Mode
// (config.DeploymentModeSaaS / DeploymentModeSelfHosted); it is process-wide,
// never per-org, which is what lets this resolver stay a single value built
// once at startup and shared by every org (see dockerAdvisoryFor).
func NewActivationResolver(cfg *config.CheckersConfig, deploymentMode string) *ActivationResolver {
	return &ActivationResolver{
		serverEnabled:       computeServerEnabled(cfg, deploymentMode),
		deploymentMode:      deploymentMode,
		localSocketOnServer: len(cfg.UnixSocketPaths) > 0 && deploymentMode != config.DeploymentModeSaaS,
	}
}

// NewLiveActivationResolver is NewActivationResolver for a resolver that must
// follow the runtime policy: checkers.enabled / checkers.disabled are read
// from cfg.Policy() on every call, so a value saved in the admin settings
// takes effect without rebuilding it. The SaaS unsafe-plugin rule and the
// socket allowlist stay startup-derived.
func NewLiveActivationResolver(cfg *config.Config) *ActivationResolver {
	resolver := NewActivationResolver(&cfg.Checkers, cfg.Deployment.Mode)
	resolver.live = cfg
	resolver.baseCfg = cfg.Checkers

	return resolver
}

// enabledSet returns the server-enabled set, live when the resolver follows the policy.
func (r *ActivationResolver) enabledSet() map[CheckType]bool {
	if r.live == nil {
		return r.serverEnabled
	}

	snapshot := r.live.Policy()
	if cached := r.liveCache.Load(); cached != nil && cached.snapshot == snapshot {
		return cached.enabled
	}

	cfg := r.baseCfg
	cfg.Enabled = snapshot.CheckersEnabled
	cfg.Disabled = snapshot.CheckersDisabled

	enabled := computeServerEnabled(&cfg, r.deploymentMode)
	r.liveCache.Store(&liveEnabled{snapshot: snapshot, enabled: enabled})

	return enabled
}

// computeServerEnabled resolves the enabled type set from the checkers config.
func computeServerEnabled(cfg *config.CheckersConfig, deploymentMode string) map[CheckType]bool {
	allMetas := ListCheckTypeMetas()
	enabled := resolveServerEnabled(cfg, allMetas)

	enabledMap := make(map[CheckType]bool, len(enabled))
	for _, checkType := range enabled {
		enabledMap[checkType] = true
	}

	// An unsafe plugin type (exec, nagios: arbitrary code outside the
	// sandbox) is off by default on a SaaS deployment's cloud nodes, unless
	// the operator lists it in checkers.enabled (spec 2026-10-17-05 §19).
	// Private-location agents do not run in SaaS mode, so they keep it.
	if deploymentMode == config.DeploymentModeSaaS {
		for idx := range allMetas {
			meta := &allMetas[idx]
			if meta.Plugin != nil && slices.Contains(meta.Labels, labelUnsafe) &&
				!slices.Contains(cfg.Enabled, string(meta.Type)) {
				delete(enabledMap, meta.Type)
			}
		}
	}

	return enabledMap
}

// IsTypeEnabled returns true if the check type is enabled at both server and org level.
func (r *ActivationResolver) IsTypeEnabled(checkType CheckType, orgDisabled []string) bool {
	if !r.enabledSet()[checkType] {
		return false
	}

	for _, disabled := range orgDisabled {
		if CheckType(disabled) == checkType {
			return false
		}
	}

	return true
}

// ListEnabledTypes returns metadata for all types that are enabled (server minus org-disabled).
func (r *ActivationResolver) ListEnabledTypes(orgDisabled []string) []CheckTypeMeta {
	all := ListCheckTypeMetas()
	result := make([]CheckTypeMeta, 0, len(all))

	for idx := range all {
		if r.IsTypeEnabled(all[idx].Type, orgDisabled) {
			result = append(result, all[idx])
		}
	}

	return result
}

// ListAllWithStatus returns all check type metadata annotated with enabled status and reason.
func (r *ActivationResolver) ListAllWithStatus(orgDisabled []string) []CheckTypeStatus {
	all := ListCheckTypeMetas()
	result := make([]CheckTypeStatus, 0, len(all))
	serverEnabled := r.enabledSet()

	for idx := range all {
		status := CheckTypeStatus{
			CheckTypeMeta: all[idx],
			Enabled:       true,
		}

		if !serverEnabled[all[idx].Type] {
			status.Enabled = false
			status.DisabledReason = "server"
		} else {
			for _, disabled := range orgDisabled {
				if CheckType(disabled) == all[idx].Type {
					status.Enabled = false
					status.DisabledReason = "organization"

					break
				}
			}
		}

		status.Advisory = dockerAdvisoryFor(all[idx].Type, r.deploymentMode)
		status.LocalSocketOnServer = all[idx].SupportsLocalSocket && r.localSocketOnServer

		result = append(result, status)
	}

	return result
}

// dockerAdvisoryFor is the catalog's half of the SaaS docker gate (spec
// 2026-09-25-22). The per-org exception — a docker check is fine in SaaS when
// it is pinned to one of THIS org's private locations — needs the org's own
// regions, which this resolver does not have (it is built once at startup and
// shared by every org, see NewActivationResolver). So the listing does not
// hide `docker` in SaaS mode: doing that would also be wrong for an org that
// does have a private location. Instead it stays listed and enabled, with an
// advisory string spelling out the rule that checks.Service.
// validateHostLocalDeploymentConfig actually enforces, so the dashboard/MCP
// caller can explain the constraint up front instead of only after a
// rejected create.
func dockerAdvisoryFor(checkType CheckType, deploymentMode string) string {
	if !IsHostLocalType(checkType) || deploymentMode != config.DeploymentModeSaaS {
		return ""
	}

	return "On this deployment, " + string(checkType) + " checks only run when pinned to one of your organization's " +
		"private locations (an agent in your own network) — shared regions reject them."
}

// CheckTypeStatus extends CheckTypeMeta with activation status.
type CheckTypeStatus struct {
	CheckTypeMeta
	Enabled        bool   `json:"enabled"`
	DisabledReason string `json:"disabledReason,omitempty"`
	// Advisory is an optional message for an otherwise-enabled type whose
	// availability depends on something the org must still satisfy (today:
	// docker in SaaS mode requires a private-location placement). Empty when
	// there is nothing to say.
	Advisory string `json:"advisory,omitempty"`
	// LocalSocketOnServer reports that this server's own workers accept a
	// Unix socket target for this type (spec 2026-11-24-01): the type
	// supports one, the server allowlist is not empty and the deployment is
	// not SaaS. A check pinned to private locations may use a socket either
	// way (the agent's allowlist decides).
	LocalSocketOnServer bool `json:"localSocketOnServer"`
}

// resolveServerEnabled applies the config precedence rules to determine server-enabled types.
func resolveServerEnabled(cfg *config.CheckersConfig, allMetas []CheckTypeMeta) []CheckType {
	// If explicit allowlist is set, use it
	if len(cfg.Enabled) > 0 {
		return intersect(cfg.Enabled, allMetas)
	}

	// Start with all types
	result := make([]CheckType, 0, len(allMetas))

	if len(cfg.EnabledLabels) > 0 {
		// Only include types matching any enabled label
		for idx := range allMetas {
			if allMetas[idx].MatchesLabels(cfg.EnabledLabels) {
				result = append(result, allMetas[idx].Type)
			}
		}
	} else {
		for idx := range allMetas {
			result = append(result, allMetas[idx].Type)
		}
	}

	// Remove disabled types
	if len(cfg.Disabled) > 0 {
		disabledSet := make(map[CheckType]bool, len(cfg.Disabled))
		for _, name := range cfg.Disabled {
			disabledSet[CheckType(name)] = true
		}

		filtered := make([]CheckType, 0, len(result))

		for _, checkType := range result {
			if !disabledSet[checkType] {
				filtered = append(filtered, checkType)
			}
		}

		result = filtered
	}

	return result
}

// intersect returns check types from the allowlist that exist in allMetas.
func intersect(allowlist []string, allMetas []CheckTypeMeta) []CheckType {
	known := make(map[CheckType]bool, len(allMetas))
	for idx := range allMetas {
		known[allMetas[idx].Type] = true
	}

	result := make([]CheckType, 0, len(allowlist))

	for _, name := range allowlist {
		checkType := CheckType(name)
		if known[checkType] {
			result = append(result, checkType)
		}
	}

	return result
}
