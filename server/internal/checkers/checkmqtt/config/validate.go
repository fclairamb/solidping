package config

import (
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// ValidateSpec validates a check spec offline: it parses the config, applies every
// rule, and fills in the spec defaults (name, slug) the create path relies on. It
// lives here rather than on the checker so `sp checks validate` reaches it without
// linking the execution client.
func ValidateSpec(spec *checkerdef.CheckSpec) error {
	cfg := &MQTTConfig{}
	if err := cfg.FromMap(spec.Config); err != nil {
		return err
	}

	if err := cfg.Validate(); err != nil {
		return err
	}

	if cfg.ConnectionUID != "" {
		defaultConnectionNames(spec, cfg)

		return nil
	}

	port := cfg.Port
	if port == 0 {
		if cfg.TLS {
			port = defaultTLSPort
		} else {
			port = DefaultPort
		}
	}

	if spec.Name == "" {
		spec.Name = fmt.Sprintf("%s:%d", cfg.Host, port)
	}

	if spec.Slug == "" {
		spec.Slug = "mqtt-" + strings.ReplaceAll(cfg.Host, ".", "-")
	}

	return nil
}

// defaultConnectionNames fills the name and slug of a check that takes its
// broker from an integration: from its topic, never from the integration's UID
// or its broker host.
func defaultConnectionNames(spec *checkerdef.CheckSpec, cfg *MQTTConfig) {
	// Validate already refused a requestTopic outside subscribe mode, where
	// topic is required: the topic is always the one to name the check after.
	topic := cfg.EffectiveTopic()

	if spec.Name == "" {
		spec.Name = topic
	}

	if spec.Slug == "" {
		spec.Slug = "mqtt-" + topicSlug(topic)
	}
}

// maxTopicSlug keeps "mqtt-" plus the topic within the 100 characters of a
// check slug.
const maxTopicSlug = 90

// topicSlug turns a topic into slug characters: lowercase letters and digits,
// every other run of characters becoming one dash.
func topicSlug(topic string) string {
	var builder strings.Builder

	dash := false

	for _, r := range strings.ToLower(topic) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			builder.WriteRune(r)

			dash = false

			continue
		}

		if !dash && builder.Len() > 0 {
			builder.WriteByte('-')

			dash = true
		}
	}

	slug := builder.String()
	if len(slug) > maxTopicSlug {
		slug = slug[:maxTopicSlug]
	}

	slug = strings.TrimRight(slug, "-")
	if slug == "" {
		return "topic"
	}

	return slug
}
