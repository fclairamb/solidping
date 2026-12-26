package checks

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// cloneCopySecrets gives the clone the secrets of its source. The envelopes
// are copied as they are, never opened: the clone is in the same
// organization, so the same key opens config_private, and it has the same
// type, target and regions, so the same agents accept config_sealed.
//
// Only for a caller who may edit the source. Cloning is open to people who may
// not (a team member cloning into their own group, a demo visitor), and the
// owner of a copy can point it at a host they control: copying the secrets
// would hand them over. Their copy has none and is created disabled, unless
// the request enables it, because it could only fail until they are typed.
func cloneCopySecrets(ctx context.Context, source, clone *models.Check, req *CloneCheckRequest) {
	if !hasSealedSecrets(source.ConfigPrivateKeys) {
		return
	}

	if canEditSource(ctx, source) {
		clone.ConfigPrivate = source.ConfigPrivate
		clone.ConfigPrivateKeys = source.ConfigPrivateKeys
		clone.ConfigSealed = source.ConfigSealed

		return
	}

	if req == nil || req.Enabled == nil {
		clone.Enabled = false
	}
}

func canEditSource(ctx context.Context, source *models.Check) bool {
	return teamaccess.FromContext(ctx).CanEditIn(source.CheckGroupUID) &&
		assertDemoMayWriteCheck(ctx, source) == nil
}

// cloneEffectiveConfig is the config a clone is validated with: its public
// config plus the secrets it carries, or placeholders for those only the
// agents can open.
func (s *Service) cloneEffectiveConfig(ctx context.Context, clone *models.Check) (map[string]any, error) {
	effective, err := s.loadDecryptedConfig(ctx, clone)
	if err != nil {
		return nil, err
	}

	if clone.ConfigPrivate == nil && clone.ConfigSealed != nil {
		injectSecretPlaceholders(clone.Type, effective, parseConfigPrivateKeys(clone.ConfigPrivateKeys))
	}

	return effective, nil
}
