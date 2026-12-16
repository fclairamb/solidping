package escalationcoverage

import "github.com/fclairamb/solidping/server/internal/db/models"

// ChannelCoverage describes ONE delivery channel a member has configured,
// stripped down to what an admin legitimately needs in order to judge paging
// coverage.
//
// Deliberately no `value`: the whole point of per-user contacts is that the
// phone number, Telegram chat id or push endpoint belongs to the member, not to
// their admin. An admin needs to know "Bob has an unverified phone" to chase him
// — not what Bob's number is.
type ChannelCoverage struct {
	Type     string `json:"type"`
	Verified bool   `json:"verified"`
	Enabled  bool   `json:"enabled"`
}

// MemberChannels projects a member's notification routes down to the
// admin-visible shape, and says whether nothing but email can reach them.
func MemberChannels(routes []*models.UserNotificationRoute) ([]ChannelCoverage, bool) {
	channels := make([]ChannelCoverage, 0, len(routes))

	for _, route := range routes {
		if route.Contact == nil {
			continue
		}

		channels = append(channels, ChannelCoverage{
			Type:     route.Contact.Type,
			Verified: route.Contact.VerifiedAt != nil,
			Enabled:  route.Enabled,
		})
	}

	return channels, IsEmailFallbackOnly(channels)
}

// IsEmailFallbackOnly reports whether nothing but email can actually reach this
// person right now.
//
// A channel counts only when it is BOTH enabled and verified: a disabled route
// is never dispatched, and an unverified phone is never paged (that is the
// whole point of verification). So "Bob added a phone but never confirmed the
// code" still reads as email-only — which is exactly the situation an admin
// needs to see, and the one a naive "has a phone contact" check would hide.
func IsEmailFallbackOnly(channels []ChannelCoverage) bool {
	for _, channel := range channels {
		if channel.Type == models.UserContactTypeEmail {
			continue
		}

		if channel.Enabled && channel.Verified {
			return false
		}
	}

	return true
}
