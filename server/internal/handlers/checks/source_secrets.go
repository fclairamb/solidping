package checks

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
)

// ErrSourceSecretsSealed means a check suggested by discovery needs the
// secrets of the check that listed it, and those are sealed for the agents
// of a private location: the server cannot read them to copy them.
var ErrSourceSecretsSealed = errors.New("the source check's secrets are encrypted in the browser")

// InheritSourceSecrets fills the secret fields of checkType that config
// leaves empty with the values stored on the source check. Discovery uses it
// when it promotes a check its source listed: a server found on a
// Pterodactyl panel is watched with the panel check's API key, which the
// suggestion never carries.
//
// It copies nothing unless the source has the same type and sends its
// secrets to the same place: every target field of the type (the keys that
// decide where the secrets go, spec 2026-11-11-01) must be equal in config
// and in the source's config. A secret config already carries is kept.
func (s *Service) InheritSourceSecrets(
	ctx context.Context, orgUID, sourceUID, checkType string, config map[string]any,
) error {
	cfg, ok := s.parseConfigFor(ctx, orgUID, checkType)
	if !ok {
		return nil
	}

	missing := missingSecrets(credentials.SecretFieldsFor(cfg), config)
	if len(missing) == 0 {
		return nil
	}

	source, err := s.db.GetCheck(ctx, orgUID, sourceUID)
	if err != nil || source == nil || source.Type != checkType {
		return nil //nolint:nilerr // no source, or another type: nothing to inherit
	}

	if !sameTarget(credentials.TargetFieldsFor(cfg), config, source.Config) {
		return nil
	}

	if source.ConfigPrivate == nil || *source.ConfigPrivate == "" {
		if hasSealedSecrets(source.ConfigPrivateKeys) {
			return ErrSourceSecretsSealed
		}

		return nil
	}

	stored, err := s.loadDecryptedConfig(ctx, source)
	if err != nil {
		return fmt.Errorf("read the source check's secrets: %w", err)
	}

	for _, key := range missing {
		if value, present := stored[key]; present {
			config[key] = value
		}
	}

	return nil
}

// missingSecrets lists the secret fields config leaves empty.
func missingSecrets(secrets []string, config map[string]any) []string {
	missing := make([]string, 0, len(secrets))

	for _, key := range secrets {
		if value, present := config[key]; !present || value == nil || value == "" {
			missing = append(missing, key)
		}
	}

	return missing
}

// sameTarget reports whether two configs send their secrets to the same place.
func sameTarget(targets []string, config, sourceConfig map[string]any) bool {
	for _, key := range targets {
		if !reflect.DeepEqual(config[key], sourceConfig[key]) {
			return false
		}
	}

	return true
}

// hasSealedSecrets reports whether a check without a server-side envelope
// still holds secrets: then they are sealed for the agents.
func hasSealedSecrets(keys *string) bool {
	return keys != nil && *keys != "" && *keys != "[]"
}
