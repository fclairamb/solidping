package config

import (
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// ValidateSpec validates a check spec offline: it parses the config, applies
// every rule, and fills in the spec defaults (name, slug) the create path
// relies on.
func ValidateSpec(spec *checkerdef.CheckSpec) error {
	cfg := &SOCKS5Config{}
	if err := cfg.FromMap(spec.Config); err != nil {
		return err
	}

	if err := cfg.Validate(); err != nil {
		return err
	}

	if spec.Name == "" {
		spec.Name = "SOCKS5: " + cfg.Addr()
	}

	if spec.Slug == "" {
		spec.Slug = "socks5-" + strings.NewReplacer(".", "-", ":", "-").Replace(cfg.Host)
	}

	return nil
}
