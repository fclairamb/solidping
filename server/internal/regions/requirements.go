package regions

import (
	"github.com/fclairamb/solidping/server/internal/checkers/checkerdef"
)

// RequiredCapabilities is what a region (or a worker) must be able to do to run
// the check. The API placement and the first-boot sample seed both read it:
// headless Chrome for a browser check, an ICMP socket for an icmp check, the pinned address family for an
// `ipVersion: ipv4|ipv6` target.
//
// The family only counts when the pin itself is one this check would accept:
// config validation runs after placement, so demanding an egress capability
// for a pin that is about to be rejected (dns, a tunneled check, dnsbl+ipv6)
// would answer "no cloud region can run this check" instead of the field error
// the caller can act on.
func RequiredCapabilities(checkType string, config map[string]any) []string {
	var required []string

	if checkerdef.CheckType(checkType) == checkerdef.CheckTypeBrowser {
		required = append(required, CapabilityBrowser)
	}

	if checkerdef.CheckType(checkType) == checkerdef.CheckTypeICMP {
		required = append(required, CapabilityICMP)
	}

	if err := checkerdef.ValidateIPVersionConfig(checkType, config); err != nil {
		return required
	}

	switch version, err := checkerdef.IPVersionFromConfig(config); {
	case err != nil:
	case version == checkerdef.IPVersionIPv6:
		required = append(required, CapabilityIPv6)
	case version == checkerdef.IPVersionIPv4:
		required = append(required, CapabilityIPv4)
	}

	return required
}
