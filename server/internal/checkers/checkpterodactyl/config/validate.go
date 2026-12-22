package config

import (
	"strings"

	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// ValidateSpec validates a check spec offline and fills in the default name
// and slug.
func ValidateSpec(spec *checkerdef.CheckSpec) error {
	cfg := &PterodactylConfig{}
	if err := cfg.FromMap(spec.Config); err != nil {
		return err
	}

	if err := cfg.Validate(); err != nil {
		return err
	}

	host := cfg.PanelHost()

	if spec.Name == "" {
		spec.Name = "Pterodactyl " + host
		if cfg.Server != "" {
			spec.Name += " · " + cfg.Server
		}
	}

	if spec.Slug == "" {
		spec.Slug = defaultSlug(host, cfg.Server)
	}

	return nil
}

// defaultSlug is `pterodactyl-<host>[-<server>]`, at most 50 characters.
func defaultSlug(host, server string) string {
	parts := []string{"pterodactyl"}
	if host != "" {
		parts = append(parts, host)
	}

	if server != "" {
		parts = append(parts, server)
	}

	slug := strings.ToLower(strings.Join(parts, "-"))
	slug = strings.NewReplacer(".", "-", ":", "-", "_", "-").Replace(slug)

	const maxSlugLen = 50
	if len(slug) > maxSlugLen {
		slug = strings.Trim(slug[:maxSlugLen], "-")
	}

	return slug
}
