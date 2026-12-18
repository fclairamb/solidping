package aichecks

import (
	"sort"

	jsconfig "github.com/fclairamb/solidping/server/internal/checkers/checkjs/config"
)

// SuggestAllowedHosts proposes an `allowedHosts` list for a js script (spec
// 2026-12-17-33): the hosts it contacts, found the way an applied repair's
// grant is (ScriptHosts), with a host that is the host of an env value
// written as its `env:KEY` form, so the list follows the env when a reader
// points it at their own server.
func SuggestAllowedHosts(script string, env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	byHost := map[string]string{}

	for _, key := range keys {
		if host := jsconfig.EnvValueHost(env[key]); host != "" {
			if _, taken := byHost[host]; !taken {
				byHost[host] = jsconfig.AllowedHostsEnvPrefix + key
			}
		}
	}

	out := []string{}
	seen := map[string]struct{}{}

	for _, host := range ScriptHosts(script, env) {
		entry := host
		if envEntry, ok := byHost[host]; ok {
			entry = envEntry
		}

		if _, dup := seen[entry]; dup || jsconfig.ValidateAllowedHostEntry(entry) != "" {
			continue
		}

		seen[entry] = struct{}{}
		out = append(out, entry)

		if len(out) == jsconfig.MaxAllowedHosts {
			break
		}
	}

	return out
}
