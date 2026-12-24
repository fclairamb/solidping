package integrations

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/notifications"
)

// CanReadCredentials reports whether a caller may read the credential values
// of an organization's integrations in full: the chat webhook URLs, the
// generic webhook URL, header values and signing secrets. Only an org admin
// (or owner) and a super admin may: the edit form, which only they can save,
// needs them. The role is read from the membership row, never from the JWT
// role claim, so a demotion takes effect on the next request. A nil user (a
// service request, a missing context) reads nothing.
func (s *Service) CanReadCredentials(ctx context.Context, user *models.User, orgUID string) bool {
	if user == nil {
		return false
	}

	if user.SuperAdmin {
		return true
	}

	member, err := s.db.GetMemberByUserAndOrg(ctx, user.UID, orgUID)
	if err != nil || member == nil {
		return false
	}

	return member.Role.AtLeast(models.MemberRoleAdmin)
}

// MaskCredentials hides, on an integration response, the settings that are
// credentials although they are stored as public settings: a webhook URL keeps
// its scheme and host ("https://hooks.slack.com/…"), a header keeps its name
// and loses its value, a webhook signing secret loses its value. Masked is set
// when anything was hidden, so the dashboard shows the value as read-only.
func MaskCredentials(resp *IntegrationResponse) {
	if resp == nil || resp.Settings == nil {
		return
	}

	connType := models.ConnectionType(resp.Type)

	for _, key := range credentials.ConnectionURLCredentialFields(connType) {
		if raw, ok := resp.Settings[key].(string); ok && raw != "" {
			resp.Settings[key] = notifications.MaskCredentialURL(raw)
			resp.Masked = true
		}
	}

	for _, key := range credentials.ConnectionCredentialHeaderFields(connType) {
		if masked := MaskHeaderValues(resp.Settings[key]); masked != nil {
			resp.Settings[key] = masked
			resp.Masked = true
		}
	}

	if connType == models.ConnectionTypeWebhook {
		for _, key := range []string{settingsKeySigningSecret, settingsKeySigningSecretPrevious} {
			if raw, ok := resp.Settings[key].(string); ok && raw != "" {
				resp.Settings[key] = notifications.CredentialURLMask
				resp.Masked = true
			}
		}
	}
}

// MaskHeaderValues returns a header map with every value replaced by the mask,
// or nil when the value is not a non-empty header map. The manifest export uses
// it too, so both hide the same thing.
func MaskHeaderValues(value any) map[string]any {
	var names []string

	switch headers := value.(type) {
	case map[string]any:
		for name := range headers {
			names = append(names, name)
		}
	case map[string]string:
		for name := range headers {
			names = append(names, name)
		}
	}

	if len(names) == 0 {
		return nil
	}

	out := make(map[string]any, len(names))
	for _, name := range names {
		out[name] = notifications.CredentialURLMask
	}

	return out
}
