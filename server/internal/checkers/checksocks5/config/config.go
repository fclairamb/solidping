// Package config holds the socks5 check's configuration: the struct, its map
// parsing and serialization, and the whole offline rule set (ValidateSpec).
//
// It is free of the execution client the parent checksocks5 package links, so
// `sp checks validate` can run the server's own validators against a
// config-as-code manifest. The parent keeps a type alias.
package config

import (
	"net"
	"strconv"
	"time"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// Config field defaults and bounds.
const (
	DefaultPort    = 1080
	DefaultTimeout = 10 * time.Second
	maxTimeout     = 60 * time.Second
	minPort        = 1
	maxPort        = 65535
	// maxCredentialLen is RFC 1929's limit on the username and the password.
	maxCredentialLen = 255
)

// Config keys.
const (
	keyHost       = "host"
	keyPort       = "port"
	keyUsername   = "username"
	keyPassword   = "password"
	keyTimeout    = "timeout"
	keyTestTarget = "testTarget"
)

// SOCKS5Config holds the configuration of a SOCKS5 proxy check. The same
// config is what a check uses when it reaches its target through this proxy
// (`tunnelCheckUid` pointing at a socks5 check).
type SOCKS5Config struct {
	// Host is the proxy's hostname or IP (required).
	Host string `json:"host"`
	// Port is the proxy's TCP port (default: 1080).
	Port int `json:"port,omitempty"`
	// Username / Password authenticate to the proxy (RFC 1929). Both empty
	// means the proxy needs no authentication. Password is a secret field.
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	// Timeout bounds the whole probe (default: 10s, at most 60s).
	Timeout time.Duration `json:"timeout,omitempty"`
	// TestTarget is an optional "host:port" the check asks the proxy to
	// CONNECT to, proving the proxy forwards and not only authenticates.
	TestTarget string `json:"testTarget,omitempty"`
}

// SecretFields declares which config keys carry secrets and are encrypted at
// rest. Implements credentials.SecretFielder.
func (c *SOCKS5Config) SecretFields() []string {
	return []string{keyPassword}
}

// TargetFields lists the config keys that decide where the secrets go: a
// browser-sealed blob is bound to them (spec 2026-11-11-01).
func (c *SOCKS5Config) TargetFields() []string {
	return []string{keyHost, keyPort}
}

// FromMap populates the configuration from a map.
func (c *SOCKS5Config) FromMap(configMap map[string]any) error {
	for _, field := range []struct {
		key string
		dst *string
	}{
		{keyHost, &c.Host}, {keyUsername, &c.Username}, {keyPassword, &c.Password}, {keyTestTarget, &c.TestTarget},
	} {
		if value, ok := configMap[field.key].(string); ok {
			*field.dst = value
		} else if configMap[field.key] != nil {
			return checkerdef.NewConfigError(field.key, "must be a string")
		}
	}

	switch port := configMap[keyPort].(type) {
	case nil:
	case int:
		c.Port = port
	case float64:
		c.Port = int(port)
	default:
		return checkerdef.NewConfigError(keyPort, "must be a number")
	}

	if timeout, ok := configMap[keyTimeout].(string); ok {
		duration, err := time.ParseDuration(timeout)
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
func (c *SOCKS5Config) GetConfig() map[string]any {
	cfg := map[string]any{keyHost: c.Host}

	if c.Port != 0 {
		cfg[keyPort] = c.Port
	}

	if c.Username != "" {
		cfg[keyUsername] = c.Username
	}

	if c.Password != "" {
		cfg[keyPassword] = c.Password
	}

	if c.Timeout != 0 {
		cfg[keyTimeout] = c.Timeout.String()
	}

	if c.TestTarget != "" {
		cfg[keyTestTarget] = c.TestTarget
	}

	return cfg
}

// Validate performs config-only validation (no network).
func (c *SOCKS5Config) Validate() error {
	if c.Host == "" {
		return checkerdef.NewRequiredConfigError(keyHost)
	}

	if c.Port != 0 && (c.Port < minPort || c.Port > maxPort) {
		return checkerdef.NewConfigErrorf(keyPort, "must be between %d and %d, got %d", minPort, maxPort, c.Port)
	}

	if c.Timeout < 0 || c.Timeout > maxTimeout {
		return checkerdef.NewConfigErrorf(keyTimeout, "must be > 0 and <= 60s, got %s", c.Timeout.String())
	}

	if err := c.validateCredentials(); err != nil {
		return err
	}

	return c.validateTestTarget()
}

// validateCredentials applies RFC 1929's limits.
func (c *SOCKS5Config) validateCredentials() error {
	if c.Password != "" && c.Username == "" {
		return checkerdef.NewConfigError(keyUsername, "is required when a password is set")
	}

	if len(c.Username) > maxCredentialLen {
		return checkerdef.NewConfigErrorf(keyUsername, "must be at most %d bytes", maxCredentialLen)
	}

	if len(c.Password) > maxCredentialLen {
		return checkerdef.NewConfigErrorf(keyPassword, "must be at most %d bytes", maxCredentialLen)
	}

	return nil
}

func (c *SOCKS5Config) validateTestTarget() error {
	if c.TestTarget == "" {
		return nil
	}

	host, port, err := net.SplitHostPort(c.TestTarget)
	if err != nil || host == "" {
		return checkerdef.NewConfigError(keyTestTarget, "must be host:port")
	}

	if portNum, convErr := strconv.Atoi(port); convErr != nil || portNum < minPort || portNum > maxPort {
		return checkerdef.NewConfigErrorf(keyTestTarget, "port must be between %d and %d", minPort, maxPort)
	}

	return nil
}

// EffectivePort is the configured port, or the default.
func (c *SOCKS5Config) EffectivePort() int {
	if c.Port == 0 {
		return DefaultPort
	}

	return c.Port
}

// EffectiveTimeout is the configured timeout, or the default.
func (c *SOCKS5Config) EffectiveTimeout() time.Duration {
	if c.Timeout == 0 {
		return DefaultTimeout
	}

	return c.Timeout
}

// Addr is the proxy's "host:port".
func (c *SOCKS5Config) Addr() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.EffectivePort()))
}
