// Package config holds the mqtt check's configuration: the struct, its
// map parsing and serialization, its key constants and the whole offline rule
// set (ValidateSpec).
//
// It is deliberately free of the execution client the parent checkmqtt package
// links, so `sp checks validate` can run the server's own validators against a
// config-as-code manifest without carrying a protocol driver. The parent keeps a
// type alias, so every existing call site is unaffected.
package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/ohler55/ojg/jp"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	httpconfig "github.com/fclairamb/solidping/server/internal/checkers/checkhttp/config"
)

const (
	// DefaultPort is a default or bound this config's rules are expressed in; it is
	// exported so the parent checker package can alias it.
	DefaultPort    = 1883
	defaultTLSPort = 8883
	defaultTopic   = "solidping/healthcheck"
	// DefaultTimeout is a default or bound this config's rules are expressed in; it is
	// exported so the parent checker package can alias it.
	DefaultTimeout = 10 * time.Second
	maxTimeout     = 30 * time.Second

	// ModeRoundtrip publishes a test message and waits for it back (default).
	ModeRoundtrip = "roundtrip"
	// ModeSubscribe reads a device's own messages on `topic` and asserts on them.
	ModeSubscribe = "subscribe"

	// MaxRequestPayload caps `requestPayload`.
	MaxRequestPayload = 64 * 1024

	keyMode               = "mode"
	keyRequestTopic       = "requestTopic"
	keyRequestPayload     = "requestPayload"
	keyWaitForPath        = "waitForPath"
	keyJSONPathAssertions = "jsonPathAssertions"
	keyVerifySsl          = "verifySsl"
	keyOutputPaths        = "outputPaths"

	// KeyConnectionUID names an MQTT integration whose broker settings the
	// check uses instead of its own (issue #1410).
	KeyConnectionUID = "connectionUid"
	// KeyHost is a broker setting a connectionUid replaces.
	KeyHost = "host"
	// KeyPort is a broker setting a connectionUid replaces.
	KeyPort = "port"
	// KeyUsername is a broker setting a connectionUid replaces.
	KeyUsername = "username"
	// KeyPassword is a broker setting a connectionUid replaces.
	KeyPassword = "password"
	// KeyTLS is a broker setting a connectionUid replaces.
	KeyTLS = "tls"
	// KeyVerifySsl is a broker setting a connectionUid replaces.
	KeyVerifySsl = keyVerifySsl

	// MaxOutputPaths caps `outputPaths`.
	MaxOutputPaths = 32
)

// MQTTConfig holds the configuration for MQTT broker health checks.
type MQTTConfig struct {
	// ConnectionUID names an integration of type mqtt of the check's
	// organization. The server resolves it into the broker settings below at
	// the claim and dispatch boundary; it is exclusive with them.
	ConnectionUID string `json:"connectionUid,omitempty"`

	Host     string        `json:"host,omitempty"`
	Port     int           `json:"port,omitempty"`
	Username string        `json:"username,omitempty"`
	Password string        `json:"password,omitempty"`
	Topic    string        `json:"topic,omitempty"`
	TLS      bool          `json:"tls,omitempty"`
	Timeout  time.Duration `json:"timeout,omitempty"`

	// Mode is ModeRoundtrip ("" means roundtrip) or ModeSubscribe.
	Mode string `json:"mode,omitempty"`
	// RequestTopic and RequestPayload (subscribe mode) are published once the
	// subscription is in place, to make a device send its state.
	RequestTopic   string `json:"requestTopic,omitempty"`
	RequestPayload string `json:"requestPayload,omitempty"`
	// WaitForPath (subscribe mode) is a JSONPath: a message that is not JSON or
	// lacks it is skipped, so partial updates do not decide the verdict.
	WaitForPath string `json:"waitForPath,omitempty"`
	// JSONPathAssertions (subscribe mode) is the http check's assertion tree,
	// applied to the accepted message.
	JSONPathAssertions *httpconfig.AssertionNode `json:"jsonPathAssertions,omitempty"`
	// VerifySsl at false skips TLS certificate verification (nil verifies).
	VerifySsl *bool `json:"verifySsl,omitempty"`
	// OutputPaths (subscribe mode) are JSONPaths: when set, the result keeps
	// only their values instead of the whole message.
	OutputPaths []string `json:"outputPaths,omitempty" jsonschema:"maxItems=32"`
	// ShareConnection ("Usable by other checks") makes the check a broker
	// check: it keeps its connection between runs, and `mqtt-listen` checks
	// listen through it (spec 2026-12-13-07).
	ShareConnection bool `json:"shareConnection,omitempty"`
}

// IsSubscribe reports whether the check reads messages instead of a round trip.
func (c *MQTTConfig) IsSubscribe() bool {
	return c.Mode == ModeSubscribe
}

// SkipTLSVerify reports whether certificate verification is turned off.
func (c *MQTTConfig) SkipTLSVerify() bool {
	return c.VerifySsl != nil && !*c.VerifySsl
}

// FromMap populates the configuration from a map.
//
//nolint:cyclop // Configuration parsing requires checking multiple field types
func (c *MQTTConfig) FromMap(configMap map[string]any) error {
	if uid, ok := configMap[KeyConnectionUID].(string); ok {
		c.ConnectionUID = uid
	} else if configMap[KeyConnectionUID] != nil {
		return checkerdef.NewConfigError(KeyConnectionUID, "must be a string")
	}

	if host, ok := configMap["host"].(string); ok {
		c.Host = host
	} else if configMap["host"] != nil {
		return checkerdef.NewConfigError("host", "must be a string")
	}

	if port, ok := configMap["port"].(int); ok {
		c.Port = port
	} else if portFloat, ok := configMap["port"].(float64); ok {
		c.Port = int(portFloat)
	} else if configMap["port"] != nil {
		return checkerdef.NewConfigError("port", "must be a number")
	}

	if username, ok := configMap["username"].(string); ok {
		c.Username = username
	} else if configMap["username"] != nil {
		return checkerdef.NewConfigError("username", "must be a string")
	}

	if password, ok := configMap["password"].(string); ok {
		c.Password = password
	} else if configMap["password"] != nil {
		return checkerdef.NewConfigError("password", "must be a string")
	}

	if topic, ok := configMap["topic"].(string); ok {
		c.Topic = topic
	} else if configMap["topic"] != nil {
		return checkerdef.NewConfigError("topic", "must be a string")
	}

	if tlsVal, ok := configMap["tls"].(bool); ok {
		c.TLS = tlsVal
	} else if configMap["tls"] != nil {
		return checkerdef.NewConfigError("tls", "must be a boolean")
	}

	if timeout, ok := configMap["timeout"].(string); ok {
		duration, err := time.ParseDuration(timeout)
		if err != nil {
			return checkerdef.NewConfigError("timeout", "must be a valid duration string")
		}

		c.Timeout = duration
	} else if configMap["timeout"] != nil {
		return checkerdef.NewConfigError("timeout", "must be a string")
	}

	return c.subscribeFromMap(configMap)
}

// subscribeFromMap reads the subscribe-mode keys and verifySsl.
func (c *MQTTConfig) subscribeFromMap(configMap map[string]any) error {
	strFields := []struct {
		key string
		dst *string
	}{
		{keyMode, &c.Mode},
		{keyRequestTopic, &c.RequestTopic},
		{keyRequestPayload, &c.RequestPayload},
		{keyWaitForPath, &c.WaitForPath},
	}

	for _, f := range strFields {
		if v, ok := configMap[f.key].(string); ok {
			*f.dst = v
		} else if configMap[f.key] != nil {
			return checkerdef.NewConfigError(f.key, "must be a string")
		}
	}

	if v, ok := configMap[keyVerifySsl].(bool); ok {
		c.VerifySsl = &v
	} else if configMap[keyVerifySsl] != nil {
		return checkerdef.NewConfigError(keyVerifySsl, "must be a boolean")
	}

	if v, ok := configMap[checkerdef.ShareConnectionConfigKey].(bool); ok {
		c.ShareConnection = v
	} else if configMap[checkerdef.ShareConnectionConfigKey] != nil {
		return checkerdef.NewConfigError(checkerdef.ShareConnectionConfigKey, "must be a boolean")
	}

	if raw := configMap[keyJSONPathAssertions]; raw != nil {
		node, err := httpconfig.ParseAssertionNode(raw)
		if err != nil {
			return checkerdef.NewConfigError(keyJSONPathAssertions, err.Error())
		}

		c.JSONPathAssertions = node
	}

	return c.outputPathsFromMap(configMap)
}

func (c *MQTTConfig) outputPathsFromMap(configMap map[string]any) error {
	raw := configMap[keyOutputPaths]
	if raw == nil {
		return nil
	}

	var items []any

	switch v := raw.(type) {
	case []any:
		items = v
	case []string:
		for _, s := range v {
			items = append(items, s)
		}
	default:
		return checkerdef.NewConfigError(keyOutputPaths, "must be a list of strings")
	}

	c.OutputPaths = make([]string, 0, len(items))

	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return checkerdef.NewConfigError(keyOutputPaths, "must be a list of strings")
		}

		c.OutputPaths = append(c.OutputPaths, s)
	}

	return nil
}

// GetConfig returns the configuration as a map.
func (c *MQTTConfig) GetConfig() map[string]any {
	cfg := map[string]any{}

	if c.ConnectionUID != "" {
		cfg[KeyConnectionUID] = c.ConnectionUID
	} else {
		cfg["host"] = c.Host
	}

	if c.Port != 0 && c.Port != DefaultPort {
		cfg["port"] = c.Port
	}

	if c.Username != "" {
		cfg["username"] = c.Username
	}

	if c.Password != "" {
		cfg["password"] = c.Password
	}

	if c.Topic != "" && c.Topic != defaultTopic {
		cfg["topic"] = c.Topic
	}

	if c.TLS {
		cfg["tls"] = c.TLS
	}

	if c.Timeout != 0 {
		cfg["timeout"] = c.Timeout.String()
	}

	c.addSubscribeConfig(cfg)

	return cfg
}

// addSubscribeConfig writes the subscribe-mode keys and verifySsl, each only
// when set, so an untouched roundtrip config never gains a key.
func (c *MQTTConfig) addSubscribeConfig(cfg map[string]any) {
	if c.Mode != "" && c.Mode != ModeRoundtrip {
		cfg[keyMode] = c.Mode
	}

	if c.RequestTopic != "" {
		cfg[keyRequestTopic] = c.RequestTopic
	}

	if c.RequestPayload != "" {
		cfg[keyRequestPayload] = c.RequestPayload
	}

	if c.WaitForPath != "" {
		cfg[keyWaitForPath] = c.WaitForPath
	}

	if c.JSONPathAssertions != nil {
		if m, ok := httpconfig.AssertionToMap(c.JSONPathAssertions); ok {
			cfg[keyJSONPathAssertions] = m
		}
	}

	if c.SkipTLSVerify() {
		cfg[keyVerifySsl] = false
	}

	if len(c.OutputPaths) > 0 {
		cfg[keyOutputPaths] = c.OutputPaths
	}

	if c.ShareConnection {
		cfg[checkerdef.ShareConnectionConfigKey] = true
	}
}

// Validate checks if the configuration is valid.
func (c *MQTTConfig) Validate() error {
	if c.ConnectionUID != "" {
		if field := c.brokerFieldSet(); field != "" {
			return checkerdef.NewConfigErrorf(
				field, "cannot be combined with %s: the MQTT integration holds the broker settings", KeyConnectionUID)
		}
	} else if c.Host == "" {
		return checkerdef.NewRequiredConfigError("host")
	}

	if c.Port < 0 || c.Port > 65535 {
		return checkerdef.NewConfigErrorf("port", "must be between 1 and 65535, got %d", c.Port)
	}

	if c.Timeout != 0 && (c.Timeout <= 0 || c.Timeout > maxTimeout) {
		return checkerdef.NewConfigErrorf(
			"timeout", "must be > 0 and <= 30s, got %s", c.Timeout.String(),
		)
	}

	switch c.Mode {
	case "", ModeRoundtrip:
		return c.validateRoundtrip()
	case ModeSubscribe:
		return c.validateSubscribe()
	default:
		return checkerdef.NewConfigErrorf(keyMode, "must be %q or %q", ModeRoundtrip, ModeSubscribe)
	}
}

// brokerFieldSet returns the first broker setting the config sets, or "".
func (c *MQTTConfig) brokerFieldSet() string {
	fields := []struct {
		key string
		set bool
	}{
		{KeyHost, c.Host != ""},
		{KeyPort, c.Port != 0},
		{KeyUsername, c.Username != ""},
		{KeyPassword, c.Password != ""},
		{KeyTLS, c.TLS},
		{KeyVerifySsl, c.VerifySsl != nil},
	}

	for _, f := range fields {
		if f.set {
			return f.key
		}
	}

	return ""
}

// SchemaExclusiveGroups implements checkerdef.SchemaExclusiveGrouper: an mqtt
// check takes its broker either from its own host or from an integration.
func (c *MQTTConfig) SchemaExclusiveGroups() [][]string {
	return [][]string{{KeyConnectionUID, KeyHost}}
}

// SchemaBaselines implements checkerdef.SchemaBaseliner: the integration
// shape, with no host.
func (c *MQTTConfig) SchemaBaselines() []map[string]any {
	return []map[string]any{{KeyConnectionUID: "00000000-0000-0000-0000-000000000000"}}
}

// SchemaNotes implements checkerdef.SchemaNoter.
func (c *MQTTConfig) SchemaNotes() []string {
	return []string{
		"`connectionUid` (the UID of an MQTT integration of the organization) replaces `host`, " +
			"`port`, `username`, `password`, `tls` and `verifySsl`; it cannot be combined with them. " +
			"The server resolves it into the integration's broker settings at each run.",
	}
}

func hasWildcard(topic string) bool {
	return strings.Contains(topic, "#") || strings.Contains(topic, "+")
}

func (c *MQTTConfig) validateRoundtrip() error {
	if c.Topic != "" && hasWildcard(c.Topic) {
		return checkerdef.NewConfigError("topic", "must not contain wildcards (# or +)")
	}

	subscribeOnly := []struct {
		key string
		set bool
	}{
		{keyRequestTopic, c.RequestTopic != ""},
		{keyRequestPayload, c.RequestPayload != ""},
		{keyWaitForPath, c.WaitForPath != ""},
		{keyJSONPathAssertions, c.JSONPathAssertions != nil},
		{keyOutputPaths, len(c.OutputPaths) > 0},
	}

	for _, f := range subscribeOnly {
		if f.set {
			return checkerdef.NewConfigErrorf(f.key, "only applies with mode %q", ModeSubscribe)
		}
	}

	return nil
}

func (c *MQTTConfig) validateSubscribe() error {
	if c.Topic == "" {
		return checkerdef.NewRequiredConfigError("topic")
	}

	if c.RequestTopic != "" && hasWildcard(c.RequestTopic) {
		return checkerdef.NewConfigError(keyRequestTopic, "must not contain wildcards (# or +)")
	}

	if c.RequestPayload != "" && c.RequestTopic == "" {
		return checkerdef.NewConfigError(keyRequestPayload, "needs requestTopic")
	}

	if len(c.RequestPayload) > MaxRequestPayload {
		return checkerdef.NewConfigErrorf(keyRequestPayload, "must be at most %d bytes", MaxRequestPayload)
	}

	if c.WaitForPath != "" {
		if _, err := jp.ParseString(c.WaitForPath); err != nil {
			return checkerdef.NewConfigErrorf(keyWaitForPath, "invalid JSONPath: %s", err)
		}
	}

	if c.JSONPathAssertions != nil {
		if err := c.JSONPathAssertions.Validate(); err != nil {
			return checkerdef.NewConfigError(keyJSONPathAssertions, err.Error())
		}
	}

	return c.validateOutputPaths()
}

func (c *MQTTConfig) validateOutputPaths() error {
	if len(c.OutputPaths) > MaxOutputPaths {
		return checkerdef.NewConfigErrorf(keyOutputPaths, "must hold at most %d paths", MaxOutputPaths)
	}

	for _, path := range c.OutputPaths {
		if path == "" {
			return checkerdef.NewConfigError(keyOutputPaths, "must not hold an empty path")
		}

		if _, err := jp.ParseString(path); err != nil {
			return checkerdef.NewConfigErrorf(keyOutputPaths, "invalid JSONPath %q: %s", path, err)
		}
	}

	return nil
}

// BrokerURL builds the MQTT broker URL from the configuration.
func (c *MQTTConfig) BrokerURL() string {
	port := c.Port
	scheme := "tcp"

	if c.TLS {
		scheme = "ssl"

		if port == 0 {
			port = defaultTLSPort
		}
	} else if port == 0 {
		port = DefaultPort
	}

	return fmt.Sprintf("%s://%s:%d", scheme, c.Host, port)
}

// EffectiveTopic returns the configured topic, or the default when none is set.
func (c *MQTTConfig) EffectiveTopic() string {
	if c.Topic != "" {
		return c.Topic
	}

	return defaultTopic
}
