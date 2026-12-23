package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// AccountExport is the body of GET /api/v1/auth/me/export: the personal data
// SolidPing holds about the caller, in a structured, machine-readable form
// (GDPR art. 15 access and art. 20 portability). Secrets are never included:
// no password hash, no 2FA seed or recovery codes, no token values. The data
// of the organizations the user belongs to (checks, incidents, ...) is the
// organization's, exported through the organization's own export.
type AccountExport struct {
	ExportedAt    time.Time                 `json:"exportedAt"`
	Profile       AccountExportProfile      `json:"profile"`
	Organizations []AccountExportMembership `json:"organizations"`
	Contacts      []AccountExportContact    `json:"contacts"`
	Identities    []AccountExportIdentity   `json:"identities"`
	Passkeys      []AccountExportPasskey    `json:"passkeys"`
	Tokens        []AccountExportToken      `json:"tokens"`
	Signup        *models.SignupAttribution `json:"signupAttribution,omitempty"`
	Preferences   *models.UserPreferences   `json:"preferences,omitempty"`
}

// AccountExportProfile is the account itself.
type AccountExportProfile struct {
	UID             string     `json:"uid"`
	Email           string     `json:"email"`
	Username        string     `json:"username,omitempty"`
	Name            string     `json:"name,omitempty"`
	AvatarURL       string     `json:"avatarUrl,omitempty"`
	EmailVerifiedAt *time.Time `json:"emailVerifiedAt,omitempty"`
	HasPassword     bool       `json:"hasPassword"`
	TOTPEnabled     bool       `json:"totpEnabled"`
	CreatedAt       time.Time  `json:"createdAt"`
	LastActiveAt    *time.Time `json:"lastActiveAt,omitempty"`
}

// AccountExportMembership is one organization the user belongs to.
type AccountExportMembership struct {
	Slug     string     `json:"slug"`
	Name     string     `json:"name,omitempty"`
	Role     string     `json:"role"`
	JoinedAt *time.Time `json:"joinedAt,omitempty"`
}

// AccountExportContact is a notification contact (email, phone, chat id...).
type AccountExportContact struct {
	Organization string     `json:"organization"`
	Type         string     `json:"type"`
	Value        string     `json:"value"`
	Label        string     `json:"label,omitempty"`
	VerifiedAt   *time.Time `json:"verifiedAt,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
}

// AccountExportIdentity is a linked identity provider account.
type AccountExportIdentity struct {
	Provider   string    `json:"provider"`
	ProviderID string    `json:"providerId"`
	CreatedAt  time.Time `json:"createdAt"`
}

// AccountExportPasskey is a registered passkey (its public key is left out).
type AccountExportPasskey struct {
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt,omitempty"`
}

// AccountExportToken is a session or access token, without its value.
type AccountExportToken struct {
	Type         string     `json:"type"`
	CreatedAt    time.Time  `json:"createdAt"`
	LastActiveAt *time.Time `json:"lastActiveAt,omitempty"`
	ExpiresAt    *time.Time `json:"expiresAt,omitempty"`
}

// ExportAccount gathers the caller's personal data.
func (s *Service) ExportAccount(ctx context.Context, userUID string) (*AccountExport, error) {
	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrUserNotFound
		}

		return nil, err
	}

	out := &AccountExport{
		ExportedAt: time.Now().UTC(),
		Profile: AccountExportProfile{
			UID:             user.UID,
			Email:           user.Email,
			Username:        user.UsernameOrEmpty(),
			Name:            user.Name,
			AvatarURL:       user.AvatarURL,
			EmailVerifiedAt: user.EmailVerifiedAt,
			HasPassword:     user.PasswordHash != nil && *user.PasswordHash != "",
			TOTPEnabled:     user.TOTPEnabled,
			CreatedAt:       user.CreatedAt,
			LastActiveAt:    user.LastActiveAt,
		},
		Organizations: []AccountExportMembership{},
		Contacts:      []AccountExportContact{},
		Identities:    []AccountExportIdentity{},
		Passkeys:      []AccountExportPasskey{},
		Tokens:        []AccountExportToken{},
		Signup:        user.SignupAttribution,
		Preferences:   user.Preferences,
	}

	if err = s.exportMemberships(ctx, userUID, out); err != nil {
		return nil, err
	}

	providers, err := s.db.ListUserProvidersByUser(ctx, userUID)
	if err != nil {
		return nil, fmt.Errorf("failed to list identity providers: %w", err)
	}

	for _, provider := range providers {
		out.Identities = append(out.Identities, AccountExportIdentity{
			Provider:   string(provider.ProviderType),
			ProviderID: provider.ProviderID,
			CreatedAt:  provider.CreatedAt,
		})
	}

	passkeys, err := s.db.ListUserPasskeysByUser(ctx, userUID)
	if err != nil {
		return nil, fmt.Errorf("failed to list passkeys: %w", err)
	}

	for _, passkey := range passkeys {
		out.Passkeys = append(out.Passkeys, AccountExportPasskey{
			Name: passkey.Name, CreatedAt: passkey.CreatedAt, LastUsedAt: passkey.LastUsedAt,
		})
	}

	tokens, err := s.db.ListUserTokens(ctx, userUID)
	if err != nil {
		return nil, fmt.Errorf("failed to list tokens: %w", err)
	}

	for _, token := range tokens {
		out.Tokens = append(out.Tokens, AccountExportToken{
			Type:         string(token.Type),
			CreatedAt:    token.CreatedAt,
			LastActiveAt: token.LastActiveAt,
			ExpiresAt:    token.ExpiresAt,
		})
	}

	return out, nil
}

// exportMemberships adds the user's organizations and, per organization, the
// contacts they receive alerts on.
func (s *Service) exportMemberships(ctx context.Context, userUID string, out *AccountExport) error {
	members, err := s.db.ListMembersByUser(ctx, userUID)
	if err != nil {
		return fmt.Errorf("failed to list memberships: %w", err)
	}

	for _, member := range members {
		entry := AccountExportMembership{Slug: member.OrganizationUID, Role: string(member.Role), JoinedAt: member.JoinedAt}
		if member.Organization != nil {
			entry.Slug = member.Organization.Slug
			entry.Name = member.Organization.Name
		}

		out.Organizations = append(out.Organizations, entry)

		routes, routeErr := s.db.ListUserContactsWithRoutes(ctx, userUID, member.OrganizationUID)
		if routeErr != nil {
			return fmt.Errorf("failed to list contacts: %w", routeErr)
		}

		for _, route := range routes {
			if route.Contact == nil {
				continue
			}

			out.Contacts = append(out.Contacts, AccountExportContact{
				Organization: entry.Slug,
				Type:         route.Contact.Type,
				Value:        route.Contact.Value,
				Label:        route.Contact.Label,
				VerifiedAt:   route.Contact.VerifiedAt,
				CreatedAt:    route.Contact.CreatedAt,
			})
		}
	}

	return nil
}
