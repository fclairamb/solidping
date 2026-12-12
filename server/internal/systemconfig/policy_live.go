package systemconfig

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/fclairamb/solidping/server/internal/config"
)

// IsPolicyParameterKey reports whether key is one of the check type /
// integration allow and deny lists, whose live snapshot must be re-resolved.
func IsPolicyParameterKey(key string) bool {
	switch ParameterKey(key) {
	case KeyCheckersEnabled, KeyCheckersDisabled, KeyIntegrationsEnabled, KeyIntegrationsDisabled:
		return true
	default:
		return false
	}
}

// ParseStringList parses a comma-separated string or a JSON array (as string or
// already decoded) into a trimmed list with empty items dropped. Never nil.
func ParseStringList(value any) []string {
	out := []string{}

	add := func(item string) {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}

	switch typed := value.(type) {
	case string:
		trimmed := strings.TrimSpace(typed)
		if strings.HasPrefix(trimmed, "[") {
			var items []string
			if err := json.Unmarshal([]byte(trimmed), &items); err == nil {
				for _, item := range items {
					add(item)
				}

				return out
			}
		}

		for _, item := range strings.Split(typed, ",") {
			add(item)
		}
	case []string:
		for _, item := range typed {
			add(item)
		}
	case []any:
		for _, item := range typed {
			if str, ok := item.(string); ok {
				add(str)
			}
		}
	}

	return out
}

// ResolvePolicy rebuilds the policy lists with the Initialize precedence:
// env > DB > base (the startup config).
func ResolvePolicy(
	ctx context.Context, store SystemParameterLister, base *config.PolicySnapshot,
) (*config.PolicySnapshot, error) {
	params, err := store.ListSystemParameters(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to load system parameters: %w", err)
	}

	paramMap := make(map[string]any, len(params))
	for _, p := range params {
		if val, ok := p.Value["value"]; ok {
			paramMap[p.Key] = val
		}
	}

	tmp := &config.Config{}
	tmp.ApplyPolicy(base)

	known := getKnownParameters()
	for i := range known {
		def := &known[i]
		if !IsPolicyParameterKey(string(def.Key)) {
			continue
		}

		if envVal := os.Getenv(def.EnvVar); envVal != "" {
			def.ApplyFunc(tmp, envVal)

			continue
		}

		if dbVal, ok := paramMap[string(def.Key)]; ok {
			def.ApplyFunc(tmp, dbVal)
		}
	}

	out := tmp.PolicyFields()

	return &out, nil
}

// RefreshPolicy re-resolves and publishes the policy of cfg, so a list saved
// in the admin settings is live without a restart.
func RefreshPolicy(ctx context.Context, store SystemParameterLister, cfg *config.Config) error {
	if cfg == nil || store == nil {
		return nil
	}

	cfg.EnableLivePolicy()

	base := cfg.PolicyBase()

	snapshot, err := ResolvePolicy(ctx, store, &base)
	if err != nil {
		return err
	}

	cfg.PublishPolicy(snapshot)

	return nil
}

// InstallPolicy publishes the (already overlaid) fields of cfg as the first
// live snapshot and installs the TTL reloader other instances rely on.
func InstallPolicy(ctx context.Context, cfg *config.Config, store SystemParameterLister) {
	if cfg == nil || store == nil {
		return
	}

	cfg.EnableLivePolicy()

	initial := cfg.PolicyFields()
	cfg.PublishPolicy(&initial)
	cfg.SetPolicyReloader(ctx, func(ctx context.Context) (*config.PolicySnapshot, error) {
		base := cfg.PolicyBase()

		return ResolvePolicy(ctx, store, &base)
	})
}
