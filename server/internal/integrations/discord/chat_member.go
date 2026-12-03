package discord

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/identitylink"
)

// Errors of the role floor on the Discord commands that change the org
// (security finding BD2).
var (
	// ErrChatNotMember is returned when a Discord command that writes comes
	// from a Discord user who is not bound to a live, joined member of the org.
	ErrChatNotMember = errors.New("discord user is not a member of the organization")
	// ErrChatRoleTooLow is returned when the bound member's role is below the
	// floor of the command.
	ErrChatRoleTooLow = errors.New("discord user's role does not allow this")
)

// requireChatMember is the floor of a Discord command attributed to a
// SolidPing user: a live account with a live, joined membership in the org,
// at minRole or above. It mirrors what the dashboard routes get from the org
// middleware, so a Discord account can never do more than its owner could in
// the dashboard, and does nothing once they are removed.
func (s *Service) requireChatMember(
	ctx context.Context, orgUID, userUID string, minRole models.MemberRole,
) error {
	if userUID == "" {
		return ErrChatNotMember
	}

	if user, err := s.db.GetUser(ctx, userUID); err != nil || user == nil {
		return ErrChatNotMember
	}

	member, err := s.db.GetMemberByUserAndOrg(ctx, userUID, orgUID)
	if err != nil || member == nil || member.JoinedAt == nil {
		return ErrChatNotMember
	}

	if !member.Role.AtLeast(minRole) {
		return ErrChatRoleTooLow
	}

	return nil
}

// memberConnection resolves the integration of guildID and checks that actor
// may act in its org with at least minRole.
func (s *Service) memberConnection(
	ctx context.Context, guildID string, actor models.ChatActor, minRole models.MemberRole,
) (*models.Integration, error) {
	conn, err := s.GetConnectionByGuildID(ctx, guildID)
	if err != nil {
		return nil, err
	}

	if err := s.requireChatMember(ctx, conn.OrganizationUID, actor.UserUID, minRole); err != nil {
		return nil, err
	}

	return conn, nil
}

// chatAuditContext attributes the audit events of a Discord command to the
// SolidPing user the Discord account is bound to, and records the Discord
// author next to it.
func chatAuditContext(ctx context.Context, actor models.ChatActor) context.Context {
	ctx = audit.WithUser(ctx, actor.UserUID, models.ActorTypeUser)

	return audit.WithChatOrigin(ctx, actor.Author.AuditOrigin())
}

// auditFieldChannelID is the field a default-channel change records.
const auditFieldChannelID = "channel_id"

// SetDefaultChannel points a guild's integration at channelID on behalf of
// actor, who must be a joined admin of the org (security finding BD2), and
// records the change in the org's audit trail.
func (s *Service) SetDefaultChannel(
	ctx context.Context, guildID string, actor models.ChatActor, channelID string, sendWelcome bool,
) error {
	conn, err := s.memberConnection(ctx, guildID, actor, models.MemberRoleAdmin)
	if err != nil {
		return err
	}

	previous, err := s.setDefaultChannel(ctx, guildID, channelID, sendWelcome)
	if err != nil {
		return err
	}

	changed, safe := audit.Changes(
		map[string]any{auditFieldChannelID: previous}, map[string]any{auditFieldChannelID: channelID})

	audit.Record(chatAuditContext(ctx, actor), s.db, conn.OrganizationUID, models.EventTypeIntegrationUpdated,
		audit.Target{Type: "integration", UID: conn.UID, Name: conn.Name},
		audit.ChangePayload(changed, safe, nil, models.JSONMap{
			"integration_type": string(models.ConnectionTypeDiscord),
		}))

	return nil
}

// commandFloor is the role a command needs and the action named in its
// refusal, or ("", "") for a read-only command anyone in the guild may run.
func commandFloor(cmd *Command) (models.MemberRole, string) {
	switch cmd.Command {
	case cmdCheck:
		return models.MemberRoleUser, "add checks"
	case cmdChecks:
		switch cmd.Subcommand {
		case subAdd:
			return models.MemberRoleUser, "add checks"
		case subRm, "remove", "delete":
			return models.MemberRoleUser, "remove checks"
		}
	case cmdComment:
		return models.MemberRoleUser, "comment on incidents"
	case cmdConfig:
		if cmd.Subcommand == subDefaultChannel {
			return models.MemberRoleAdmin, "change where alerts go"
		}
	}

	return "", ""
}

// chatMember resolves the SolidPing member the invoking Discord account is
// bound to, and checks that member is joined to the guild's org with at least
// minRole. The refusal, when non-nil, is the ephemeral reply to send instead.
// The texts match the Slack ones (slackMember).
func chatMember(
	ctx context.Context, svc *Service, cmd *Command, minRole models.MemberRole, action string,
) (models.ChatActor, *CommandResponse) {
	actor := models.ChatActor{Author: &models.ChatAuthor{
		Platform: string(models.ConnectionTypeDiscord),
		UserID:   cmd.UserID, UserName: cmd.UserName, WorkspaceID: cmd.GuildID,
	}}

	conn, err := svc.GetConnectionByGuildID(ctx, cmd.GuildID)
	if err != nil || conn == nil {
		return actor, ephemeral(notConnectedMessage)
	}

	userUID, refusal := svc.boundMember(ctx, conn, cmd.UserID, minRole, action)
	if refusal != "" {
		return actor, ephemeral(refusal)
	}

	actor.UserUID = userUID

	return actor, nil
}

// boundMember resolves the SolidPing member the Discord account discordUserID
// is bound to in conn's org, and checks that member is joined with at least
// minRole. It returns the member's user uid, or the refusal text to reply with
// (the Discord commands and the Acknowledge button share these texts).
func (s *Service) boundMember(
	ctx context.Context, conn *models.Integration, discordUserID string, minRole models.MemberRole, action string,
) (string, string) {
	userUID := identitylink.DiscordUserToMember(ctx, s.db, conn, discordUserID)
	if userUID == "" {
		return "", fmt.Sprintf(
			"🔒 Your Discord account is not linked to a SolidPing user, so SolidPing cannot act on your behalf. "+
				"Connect your Discord account in %s, then try again.",
			s.dashLink(ctx, conn.OrganizationUID, "/account/notifications", "Account → Notifications"))
	}

	switch err := s.requireChatMember(ctx, conn.OrganizationUID, userUID, minRole); {
	case errors.Is(err, ErrChatRoleTooLow):
		role := models.MemberRole("")
		if member, _ := s.db.GetMemberByUserAndOrg(ctx, userUID, conn.OrganizationUID); member != nil {
			role = member.Role
		}

		if minRole == models.MemberRoleUser {
			return "", fmt.Sprintf(
				"🔒 Your SolidPing role (%s) is read-only: ask an admin for the `%s` role to %s.",
				role, minRole, action)
		}

		return "", fmt.Sprintf(
			"🔒 Your SolidPing role (%s) is not enough: ask an admin for the `%s` role to %s.",
			role, minRole, action)
	case err != nil:
		return "", "🔒 Your SolidPing account is not a member of this organization."
	}

	return userUID, ""
}

// dashLink renders a Discord markdown link into the org's dashboard, or the
// bare label when no base URL is configured.
func (s *Service) dashLink(ctx context.Context, orgUID, path, label string) string {
	if s.cfg == nil || s.cfg.Server.BaseURL == "" {
		return label
	}

	org, err := s.db.GetOrganization(ctx, orgUID)
	if err != nil || org == nil {
		return label
	}

	return fmt.Sprintf("[%s](%s%s/orgs/%s%s)", label,
		strings.TrimRight(s.cfg.Server.BaseURL, "/"), config.DashboardBasePath, org.Slug, path)
}
