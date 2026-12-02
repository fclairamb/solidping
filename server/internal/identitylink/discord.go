package identitylink

import (
	"context"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// DiscordIdentity is one resolved Discord account for a member.
type DiscordIdentity struct {
	// ExternalID is the Discord user id (a snowflake), the thing `<@…>` needs.
	ExternalID string
	// DisplayName is the provider-side label when the source knows one. Empty
	// for sources that only carry an id — the caller then keeps the SolidPing
	// display name, which is what it would have rendered anyway.
	DisplayName string
	// Source names where the id came from, for logs and tests: SourceContact or
	// SourceAuthProvider.
	Source string
}

// DeclaredDiscordIdentity returns the Discord user id this member declared for
// themselves, or nil.
//
// Resolution order:
//
//  1. a `discord` notification contact in this org — the member connected their
//     own account, so Discord itself attested the binding;
//  2. the member's Discord sign-in (`user_providers`).
//
// # There is deliberately NO guild scoping, unlike the Slack twin
//
// A Discord user id is GLOBAL. The same snowflake addresses the same human in
// every server on Discord, so there is no cross-workspace mistake to guard
// against and nothing to compare an integration's guild id to. That is why this
// function takes no team id, checks no `organization_providers` row, and does not
// care how many Discord integrations the org has — every one of the Slack
// resolver's three rules exists purely to prevent a mistake that cannot happen
// here.
//
// The consequence, which is the thing to know before reading a bug report about
// it: a mention only PINGS a member who is actually in the guild being posted
// to. For anyone else, Discord renders `<@id>` as an inert mention — visible
// text naming the right person, delivering no notification. That is a strictly
// better failure than Slack's would be (a wrong person pinged), which is why it
// is accepted rather than guarded, but it does mean "the mention rendered" is not
// the same claim as "the member was notified". The `AllowedMentions` allow-list
// is unaffected either way.
//
// Deliberately does NOT consider `user_integration_identities` — that row is the
// admin's answer and always outranks this one, so layering the two is the
// caller's job (and lets SyncIdentities use this as a pure fallback).
//
// Best-effort, nil on any doubt: a mention is a nicety and must never break a
// send.
func DeclaredDiscordIdentity(
	ctx context.Context, dbSvc db.Service, integration *models.Integration, userUID string,
) *DiscordIdentity {
	if dbSvc == nil || integration == nil || userUID == "" {
		return nil
	}

	if integration.Type != models.ConnectionTypeDiscord {
		return nil
	}

	orgUID := integration.OrganizationUID

	if id := discordContactIdentity(ctx, dbSvc, orgUID, userUID); id != nil {
		return id
	}

	return discordAuthProviderIdentity(ctx, dbSvc, userUID)
}

// discordContactIdentity implements rule 1.
func discordContactIdentity(
	ctx context.Context, dbSvc db.Service, orgUID, userUID string,
) *DiscordIdentity {
	routes, err := dbSvc.ListUserContactsWithRoutes(ctx, userUID, orgUID)
	if err != nil {
		return nil
	}

	for _, route := range routes {
		contact := route.Contact
		if contact == nil || contact.Type != models.UserContactTypeDiscord || contact.Value == "" {
			continue
		}

		return &DiscordIdentity{ExternalID: contact.Value, Source: SourceContact}
	}

	return nil
}

// discordAuthProviderIdentity implements rule 2.
func discordAuthProviderIdentity(
	ctx context.Context, dbSvc db.Service, userUID string,
) *DiscordIdentity {
	providers, err := dbSvc.ListUserProvidersByUser(ctx, userUID)
	if err != nil {
		return nil
	}

	for _, provider := range providers {
		if provider.ProviderType == models.ProviderTypeDiscord && provider.ProviderID != "" {
			return &DiscordIdentity{ExternalID: provider.ProviderID, Source: SourceAuthProvider}
		}
	}

	return nil
}

// DiscordUserToMember resolves the SolidPing member a Discord user id belongs
// to in the org `integration` is connected to, or "" when nobody claims it.
//
// This is the reverse of DeclaredDiscordIdentity, used by the chat commands
// that change the org (`checks add`, `checks rm`, `comment`, `config
// default-channel`, security finding BD2): they must act as a real SolidPing
// user with that user's role, never as "whoever is in the guild".
//
// Only a binding Discord itself vouched for counts: the member's Discord
// sign-in (`user_providers`), or a `discord` contact in this org that is
// verified. Both are only ever created from an OAuth round trip, never from a
// typed value. The admin's `user_integration_identities` mapping is NOT
// consulted: it is a label for mentions, typed by hand, not proof that the
// person behind the snowflake is that member.
//
// Two members claiming the same Discord id is ambiguous and resolves to
// nobody: an action attributed to the wrong person is worse than a refusal.
func DiscordUserToMember(
	ctx context.Context, dbSvc db.Service, integration *models.Integration, discordUserID string,
) string {
	if dbSvc == nil || integration == nil || discordUserID == "" ||
		integration.Type != models.ConnectionTypeDiscord {
		return ""
	}

	members, err := dbSvc.ListMembersByOrg(ctx, integration.OrganizationUID)
	if err != nil {
		return ""
	}

	found := ""

	for _, member := range members {
		if member == nil || member.UserUID == "" || member.UserUID == found {
			continue
		}

		if !discordBoundTo(ctx, dbSvc, integration.OrganizationUID, member.UserUID, discordUserID) {
			continue
		}

		if found != "" {
			return ""
		}

		found = member.UserUID
	}

	return found
}

// discordBoundTo reports whether userUID holds a verified binding to the
// Discord account discordUserID: a verified `discord` contact in orgUID, or a
// Discord sign-in.
func discordBoundTo(ctx context.Context, dbSvc db.Service, orgUID, userUID, discordUserID string) bool {
	if routes, err := dbSvc.ListUserContactsWithRoutes(ctx, userUID, orgUID); err == nil {
		for _, route := range routes {
			contact := route.Contact
			if contact != nil && contact.Type == models.UserContactTypeDiscord &&
				contact.Value == discordUserID && contact.VerifiedAt != nil {
				return true
			}
		}
	}

	providers, err := dbSvc.ListUserProvidersByUser(ctx, userUID)
	if err != nil {
		return false
	}

	for _, provider := range providers {
		if provider != nil && provider.ProviderType == models.ProviderTypeDiscord &&
			provider.ProviderID == discordUserID {
			return true
		}
	}

	return false
}
