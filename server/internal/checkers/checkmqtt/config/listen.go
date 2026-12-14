package config

import (
	"strings"

	"github.com/ohler55/ojg/jp"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
	httpconfig "github.com/fclairamb/solidping/server/internal/checkers/checkhttp/config"
)

const (
	keyTopic         = "topic"
	keyCountRetained = "countRetained"

	// maxTopicFilter is the longest topic filter MQTT allows (a UTF-8 string
	// with a two-byte length).
	maxTopicFilter = 65535

	listenSlugPrefix = "mqtt-listen-"
	maxListenSlug    = 60
)

// ListenConfig is the configuration of an `mqtt-listen` check (spec
// 2026-12-13-07): a passive check that alerts when a topic stays silent for
// longer than the check's period.
//
// It has no broker settings of its own. It listens on the connection that its
// broker check keeps between runs.
type ListenConfig struct {
	// BrokerCheckUID is the `mqtt` check with shareConnection it listens
	// through.
	BrokerCheckUID string `json:"brokerCheckUid"`
	// Topic is the topic filter, `+` and `#` allowed.
	Topic string `json:"topic"`
	// WaitForPath is a JSONPath: a message that is not JSON or lacks it is
	// ignored, so it is neither a beat nor a failure.
	WaitForPath string `json:"waitForPath,omitempty"`
	// JSONPathAssertions is the http check's assertion tree, applied to each
	// accepted message.
	JSONPathAssertions *httpconfig.AssertionNode `json:"jsonPathAssertions,omitempty"`
	// OutputPaths are JSONPaths: when set, a signal keeps only their values
	// instead of the whole message.
	OutputPaths []string `json:"outputPaths,omitempty" jsonschema:"maxItems=32"`
	// CountRetained makes a retained message count as a beat. Off by default:
	// a broker replays a retained message to every new subscription, however
	// old it is.
	CountRetained bool `json:"countRetained,omitempty"`
}

// FromMap populates the configuration from a map.
func (c *ListenConfig) FromMap(configMap map[string]any) error {
	strFields := []struct {
		key string
		dst *string
	}{
		{checkerdef.BrokerCheckUIDConfigKey, &c.BrokerCheckUID},
		{keyTopic, &c.Topic},
		{keyWaitForPath, &c.WaitForPath},
	}

	for _, f := range strFields {
		if v, ok := configMap[f.key].(string); ok {
			*f.dst = v
		} else if configMap[f.key] != nil {
			return checkerdef.NewConfigError(f.key, "must be a string")
		}
	}

	if v, ok := configMap[keyCountRetained].(bool); ok {
		c.CountRetained = v
	} else if configMap[keyCountRetained] != nil {
		return checkerdef.NewConfigError(keyCountRetained, "must be a boolean")
	}

	if raw := configMap[keyJSONPathAssertions]; raw != nil {
		node, err := httpconfig.ParseAssertionNode(raw)
		if err != nil {
			return checkerdef.NewConfigError(keyJSONPathAssertions, err.Error())
		}

		c.JSONPathAssertions = node
	}

	// The output paths have the rules of the mqtt check's.
	paths := &MQTTConfig{}
	if err := paths.outputPathsFromMap(configMap); err != nil {
		return err
	}

	c.OutputPaths = paths.OutputPaths

	return nil
}

// GetConfig returns the configuration as a map.
func (c *ListenConfig) GetConfig() map[string]any {
	cfg := map[string]any{
		checkerdef.BrokerCheckUIDConfigKey: c.BrokerCheckUID,
		keyTopic:                           c.Topic,
	}

	if c.WaitForPath != "" {
		cfg[keyWaitForPath] = c.WaitForPath
	}

	if c.JSONPathAssertions != nil {
		if m, ok := httpconfig.AssertionToMap(c.JSONPathAssertions); ok {
			cfg[keyJSONPathAssertions] = m
		}
	}

	if len(c.OutputPaths) > 0 {
		cfg[keyOutputPaths] = c.OutputPaths
	}

	if c.CountRetained {
		cfg[keyCountRetained] = true
	}

	return cfg
}

// SecretFields declares which config keys carry secrets: none. The broker
// credentials belong to the broker check.
func (c *ListenConfig) SecretFields() []string {
	return []string{}
}

// Validate checks if the configuration is valid. Whether brokerCheckUid names
// a broker check of the organization is checked by the checks service, which
// has the database.
func (c *ListenConfig) Validate() error {
	if c.BrokerCheckUID == "" {
		return checkerdef.NewRequiredConfigError(checkerdef.BrokerCheckUIDConfigKey)
	}

	if err := ValidateTopicFilter(c.Topic); err != nil {
		return err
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

	return (&MQTTConfig{OutputPaths: c.OutputPaths}).validateOutputPaths()
}

// ValidateTopicFilter checks an MQTT topic filter: `+` stands for one whole
// level, `#` for the rest and only as the last level.
func ValidateTopicFilter(filter string) error {
	if filter == "" {
		return checkerdef.NewRequiredConfigError(keyTopic)
	}

	if len(filter) > maxTopicFilter {
		return checkerdef.NewConfigErrorf(keyTopic, "must be at most %d bytes", maxTopicFilter)
	}

	if strings.ContainsRune(filter, 0) {
		return checkerdef.NewConfigError(keyTopic, "must not contain a null character")
	}

	levels := strings.Split(filter, "/")

	for i, level := range levels {
		switch {
		case level == "#":
			if i != len(levels)-1 {
				return checkerdef.NewConfigError(keyTopic, "# is only allowed as the last level")
			}
		case level == "+":
		case strings.ContainsAny(level, "#+"):
			return checkerdef.NewConfigError(keyTopic, "+ and # must stand for a whole level")
		}
	}

	return nil
}

// AsMessageRules returns the part of the config that judges one message, in
// the shape the mqtt check's subscribe mode uses, so both judge a message
// with the same code.
func (c *ListenConfig) AsMessageRules() *MQTTConfig {
	return &MQTTConfig{
		Mode:               ModeSubscribe,
		Topic:              c.Topic,
		WaitForPath:        c.WaitForPath,
		JSONPathAssertions: c.JSONPathAssertions,
		OutputPaths:        c.OutputPaths,
	}
}

// ValidateListenSpec validates an `mqtt-listen` check spec offline and fills in
// the spec defaults (name, slug) the create path relies on.
func ValidateListenSpec(spec *checkerdef.CheckSpec) error {
	cfg := &ListenConfig{}
	if err := cfg.FromMap(spec.Config); err != nil {
		return err
	}

	if err := cfg.Validate(); err != nil {
		return err
	}

	if spec.Name == "" {
		spec.Name = cfg.Topic
	}

	if spec.Slug == "" {
		spec.Slug = listenSlug(cfg.Topic)
	}

	return nil
}

// listenSlug builds a slug from a topic filter: lowercase letters, digits and
// single dashes, with the wildcards spelled out.
func listenSlug(topic string) string {
	var builder strings.Builder

	builder.WriteString(listenSlugPrefix)

	lastDash := true

	for _, char := range strings.ToLower(topic) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9':
			builder.WriteRune(char)

			lastDash = false
		case char == '#' || char == '+':
			if !lastDash {
				builder.WriteByte('-')
			}

			builder.WriteString("all")

			lastDash = false
		default:
			if !lastDash {
				builder.WriteByte('-')
				lastDash = true
			}
		}
	}

	slug := strings.TrimRight(builder.String(), "-")
	if len(slug) > maxListenSlug {
		slug = strings.TrimRight(slug[:maxListenSlug], "-")
	}

	if slug == strings.TrimRight(listenSlugPrefix, "-") {
		return listenSlugPrefix + "topic"
	}

	return slug
}
