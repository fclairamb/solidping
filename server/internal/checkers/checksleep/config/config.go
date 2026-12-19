// Package config holds the sleep check's configuration: the struct, its
// map parsing and serialization, its key constants and the whole offline rule
// set (ValidateSpec).
//
// It is deliberately free of the execution client the parent checksleep package
// links, so `sp checks validate` can run the server's own validators against a
// config-as-code manifest without carrying a protocol driver. The parent keeps a
// type alias, so every existing call site is unaffected.
package config

import (
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// ConfigKeySleepMs is the JSON/config key for the sleep duration.
const ConfigKeySleepMs = "sleep_ms"

// SleepConfig holds the configuration for the synthetic sleep check.
//
// The sleep check performs no network I/O. It simply sleeps for a configured
// duration (optionally jittered) and returns a configurable status. Its cost is
// exactly SleepMs, which makes it a precise, deterministic load generator for
// exercising the scheduler (cost EWMA, cost-aware timeout, delay EWMA) without
// any real endpoint. It is a synthetic/testing check type and is NOT a
// customer-facing feature.
type SleepConfig struct {
	// SleepMs is how long to sleep, in milliseconds (required, >0, <= cap).
	SleepMs int `json:"sleep_ms,omitempty"` //nolint:tagliatelle // API uses snake_case

	// JitterMs adds a random ± jitter to the sleep, in milliseconds
	// (optional, >=0 and < SleepMs). 0 = deterministic timing.
	JitterMs int `json:"jitter_ms,omitempty"` //nolint:tagliatelle // API uses snake_case

	// Status optionally forces the returned status: ""|up|down|timeout|error
	// (default up). It is returned after sleeping.
	Status string `json:"status,omitempty"`
	// DiscoverCount is how many things a listing of this check finds
	// (spec 2026-12-19-02), named thing-0001 to thing-N: a synthetic source
	// for the tests of discovery from a check. 0 lists nothing.
	DiscoverCount int `json:"discoverCount,omitempty"`
	// DiscoverLabelSuffix is appended to the label of every thing listed, to
	// test a rename at the source.
	DiscoverLabelSuffix string `json:"discoverLabelSuffix,omitempty"`
}

// MaxDiscoverCount caps DiscoverCount.
const MaxDiscoverCount = 100000

// FromMap populates the configuration from a map.
func (c *SleepConfig) FromMap(configMap map[string]any) error {
	if v, ok := readIntKey(configMap, ConfigKeySleepMs); ok {
		c.SleepMs = v
	} else if configMap[ConfigKeySleepMs] != nil {
		return checkerdef.NewConfigError(ConfigKeySleepMs, "must be a number")
	}

	if v, ok := readIntKey(configMap, "jitter_ms"); ok {
		c.JitterMs = v
	} else if configMap["jitter_ms"] != nil {
		return checkerdef.NewConfigError("jitter_ms", "must be a number")
	}

	if status, ok := configMap["status"].(string); ok {
		c.Status = status
	} else if configMap["status"] != nil {
		return checkerdef.NewConfigError("status", "must be a string")
	}

	if v, ok := readIntKey(configMap, "discoverCount"); ok {
		c.DiscoverCount = v
	} else if configMap["discoverCount"] != nil {
		return checkerdef.NewConfigError("discoverCount", "must be a number")
	}

	if suffix, ok := configMap["discoverLabelSuffix"].(string); ok {
		c.DiscoverLabelSuffix = suffix
	} else if configMap["discoverLabelSuffix"] != nil {
		return checkerdef.NewConfigError("discoverLabelSuffix", "must be a string")
	}

	return nil
}

// GetConfig returns the configuration as a map.
func (c *SleepConfig) GetConfig() map[string]any {
	cfg := map[string]any{
		ConfigKeySleepMs: c.SleepMs,
	}

	if c.JitterMs != 0 {
		cfg["jitter_ms"] = c.JitterMs
	}

	if c.Status != "" {
		cfg["status"] = c.Status
	}

	if c.DiscoverCount != 0 {
		cfg["discoverCount"] = c.DiscoverCount
	}

	if c.DiscoverLabelSuffix != "" {
		cfg["discoverLabelSuffix"] = c.DiscoverLabelSuffix
	}

	return cfg
}

// readIntKey reads an integer field, accepting both int and float64 (JSON
// numbers decode to float64).
func readIntKey(configMap map[string]any, key string) (int, bool) {
	switch v := configMap[key].(type) {
	case int:
		return v, true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}
