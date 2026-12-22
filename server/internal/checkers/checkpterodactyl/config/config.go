// Package config holds the pterodactyl check's configuration: the struct, its
// map parsing and serialization, its key constants and the whole offline rule
// set (ValidateSpec).
//
// It is deliberately free of the HTTP client the parent checkpterodactyl
// package links, so `sp checks validate` can run the server's own validators
// against a config-as-code manifest. The parent keeps a type alias.
package config

import (
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

const (
	defaultTimeout = 10 * time.Second
	maxTimeout     = 30 * time.Second
	maxPercent     = 100
)

// Config map keys, kept as constants so FromMap and GetConfig cannot drift.
const (
	KeyURL              = "url"
	KeyAPIKey           = "apiKey"
	KeyServer           = "server"
	KeyMaxCPUPercent    = "maxCpuPercent"
	KeyMaxMemoryPercent = "maxMemoryPercent"
	KeyMaxDiskPercent   = "maxDiskPercent"
	keyTimeout          = "timeout"
)

// serverIdentifier is the short identifier (8 characters) or the UUID of a
// Pterodactyl server, as the Client API accepts it in a path.
var serverIdentifier = regexp.MustCompile(`^[A-Za-z0-9-]{1,64}$`)

// PterodactylConfig is the configuration of a check on a Pterodactyl (or
// Pelican) panel, through its Client API.
//
// Without Server, the check watches the panel: it answers and accepts the
// key, and with discovery on it lists the servers the key can see. With
// Server, it watches that server: its state and its resource usage.
type PterodactylConfig struct {
	// URL is the base URL of the panel (https://panel.acme.com).
	URL string `json:"url"`
	// APIKey is a Client API key (ptlc_...). A secret: encrypted at rest.
	APIKey string `json:"apiKey"`
	// Server is the identifier of one server (8 characters, or its UUID).
	Server string `json:"server,omitempty"`
	// MaxCPUPercent, MaxMemoryPercent and MaxDiskPercent are warning
	// thresholds in percent of the server's own limits. 0 disables one. A
	// limit of 0 (unlimited) in the panel disables it too.
	MaxCPUPercent    int `json:"maxCpuPercent,omitempty"`
	MaxMemoryPercent int `json:"maxMemoryPercent,omitempty"`
	MaxDiskPercent   int `json:"maxDiskPercent,omitempty"`
	// Timeout caps each API call; default 10s, max 30s.
	Timeout time.Duration `json:"timeout,omitempty"`
}

// FromMap populates the configuration from a map.
func (c *PterodactylConfig) FromMap(configMap map[string]any) error {
	for _, field := range []struct {
		key string
		dst *string
	}{{KeyURL, &c.URL}, {KeyAPIKey, &c.APIKey}, {KeyServer, &c.Server}} {
		if value, ok := configMap[field.key].(string); ok {
			*field.dst = strings.TrimSpace(value)
		} else if configMap[field.key] != nil {
			return checkerdef.NewConfigError(field.key, "must be a string")
		}
	}

	for _, field := range c.percentFields() {
		key, dst := field.key, field.dst

		switch value := configMap[key].(type) {
		case nil:
		case float64:
			if value != float64(int(value)) {
				return checkerdef.NewConfigError(key, "must be a whole number")
			}

			*dst = int(value)
		case int:
			*dst = value
		default:
			return checkerdef.NewConfigError(key, "must be a number")
		}
	}

	if value, ok := configMap[keyTimeout].(string); ok {
		duration, err := time.ParseDuration(value)
		if err != nil {
			return checkerdef.NewConfigError(keyTimeout, "must be a valid duration string")
		}

		c.Timeout = duration
	} else if configMap[keyTimeout] != nil {
		return checkerdef.NewConfigError(keyTimeout, "must be a string")
	}

	return nil
}

// GetConfig returns the configuration as a map.
func (c *PterodactylConfig) GetConfig() map[string]any {
	cfg := map[string]any{KeyURL: c.URL}

	if c.APIKey != "" {
		cfg[KeyAPIKey] = c.APIKey
	}

	if c.Server != "" {
		cfg[KeyServer] = c.Server
	}

	for _, field := range c.percentFields() {
		if *field.dst != 0 {
			cfg[field.key] = *field.dst
		}
	}

	if c.Timeout != 0 {
		cfg[keyTimeout] = c.Timeout.String()
	}

	return cfg
}

// Validate checks the configuration without any network call.
func (c *PterodactylConfig) Validate() error {
	if err := c.validateURL(); err != nil {
		return err
	}

	if c.APIKey == "" {
		return checkerdef.NewRequiredConfigError(KeyAPIKey)
	}

	if c.Server != "" && !serverIdentifier.MatchString(c.Server) {
		return checkerdef.NewConfigError(KeyServer, "must be the server identifier (letters, digits and dashes)")
	}

	for _, field := range c.percentFields() {
		if *field.dst < 0 || *field.dst > maxPercent {
			return checkerdef.NewConfigErrorf(field.key, "must be between 0 (off) and 100, got %d", *field.dst)
		}
	}

	if c.Timeout != 0 && (c.Timeout <= 0 || c.Timeout > maxTimeout) {
		return checkerdef.NewConfigErrorf(keyTimeout, "must be > 0 and <= 30s, got %s", c.Timeout.String())
	}

	return nil
}

// validateURL checks the panel URL: http or https, with a host, and nothing
// that would travel with the key (credentials, a query, a fragment).
func (c *PterodactylConfig) validateURL() error {
	if c.URL == "" {
		return checkerdef.NewRequiredConfigError(KeyURL)
	}

	parsed, err := url.Parse(c.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return checkerdef.NewConfigError(KeyURL, "must be an http:// or https:// URL")
	}

	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return checkerdef.NewConfigError(KeyURL, "must not carry credentials, a query or a fragment")
	}

	return nil
}

// percentField is one of the three warning thresholds.
type percentField struct {
	key string
	dst *int
}

// percentFields are the thresholds, in a stable order.
func (c *PterodactylConfig) percentFields() []percentField {
	return []percentField{
		{KeyMaxCPUPercent, &c.MaxCPUPercent},
		{KeyMaxMemoryPercent, &c.MaxMemoryPercent},
		{KeyMaxDiskPercent, &c.MaxDiskPercent},
	}
}

// SecretFields implements credentials.SecretFielder: the API key is
// encrypted at rest and never echoed back.
func (c *PterodactylConfig) SecretFields() []string {
	return []string{KeyAPIKey}
}

// TargetFields lists the config keys that decide where the key goes: only
// the panel URL. The server identifier does not change the destination, so
// the checks a panel check suggests can share its key.
func (c *PterodactylConfig) TargetFields() []string {
	return []string{KeyURL}
}

// BaseURL is the panel URL without its trailing slashes.
func (c *PterodactylConfig) BaseURL() string {
	return strings.TrimRight(c.URL, "/")
}

// ResolveTimeout returns the per-call timeout, 10s by default.
func (c *PterodactylConfig) ResolveTimeout() time.Duration {
	if c.Timeout != 0 {
		return c.Timeout
	}

	return defaultTimeout
}

// PanelHost is the host of the panel URL, "" when it cannot be read.
func (c *PterodactylConfig) PanelHost() string {
	parsed, err := url.Parse(c.URL)
	if err != nil {
		return ""
	}

	return parsed.Hostname()
}

var _ checkerdef.Config = (*PterodactylConfig)(nil)
