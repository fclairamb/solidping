package msteams

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Errors of the role floor on the Teams commands that change the org
// (security finding BD2).
var (
	// ErrChatNotMember is returned when a Teams command that writes comes from
	// a sender who is not mapped to a live, joined member of the org.
	ErrChatNotMember = errors.New("teams user is not a member of the organization")
	// ErrChatRoleTooLow is returned when the mapped member's role is below the
	// floor of the command.
	ErrChatRoleTooLow = errors.New("teams user's role does not allow this")
)

// requireChatMember is the floor of a Teams command attributed to a SolidPing
// user: a live account with a live, joined membership in the org, at minRole
// or above, as the dashboard's org middleware requires.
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

// writerOrg resolves the org a tenant is linked to and checks that actor is a
// joined member of it with at least the `user` role.
func (s *Service) writerOrg(
	ctx context.Context, tenantID string, actor models.ChatActor,
) (*models.Organization, error) {
	org, err := s.orgForTenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}

	if err := s.requireChatMember(ctx, org.UID, actor.UserUID, models.MemberRoleUser); err != nil {
		return nil, err
	}

	return org, nil
}

// chatAuditContext attributes the audit events of a Teams command to the
// SolidPing user behind it and records the Teams author next to it.
func chatAuditContext(ctx context.Context, actor models.ChatActor) context.Context {
	ctx = audit.WithUser(ctx, actor.UserUID, models.ActorTypeUser)

	return audit.WithChatOrigin(ctx, models.JSONMap{
		"platform":  string(models.ConnectionTypeMSTeamsBot),
		"user_id":   actor.TeamsUserID,
		"tenant_id": actor.TeamsTenantID,
	})
}

// teamsActor is the Teams-side author of an activity. It carries no SolidPing
// user: Teams has no mapping from a Microsoft 365 user to a member yet, so
// every write the service is asked to make with it is refused.
func teamsActor(activity *Activity) models.ChatActor {
	actor := models.ChatActor{TeamsTenantID: activity.TenantID()}

	if activity.From != nil {
		actor.TeamsUserID = activity.From.AadObjID
		if actor.TeamsUserID == "" {
			actor.TeamsUserID = activity.From.ID
		}
	}

	return actor
}

// commandFloor is the action a command that changes the org performs and the
// dashboard page where it can be done instead, or ("", "") for a command
// anyone in the tenant may run (`checks list`, `results`, `incidents`, `help`,
// and `link`, which has its own one-time-code check).
func commandFloor(cmd *ParsedCommand) (string, string) {
	switch cmd.Command {
	case cmdChecks:
		switch cmd.Subcommand {
		case subAdd:
			return "add checks", "/checks"
		case "rm", "remove", "delete":
			return "remove checks", "/checks"
		}
	case cmdConfig:
		if cmd.Subcommand == subDefaultChannel {
			return "change where notifications go", "/integrations"
		}
	}

	return "", ""
}

// refuseUnmappedWriter answers a command that changes the org (security
// finding BD2).
//
// Teams has no mapping from a Microsoft 365 user to a SolidPing member yet, so
// SolidPing cannot tell whether the sender may do this, and anyone in the
// tenant can message the bot. Until a later spec maps them through a Microsoft
// sign-in provider (tenant + object id), the command is refused with a pointer
// to the dashboard, where the role model applies.
func (h *Handler) refuseUnmappedWriter(ctx context.Context, activity *Activity, cmd *ParsedCommand) error {
	action, path := commandFloor(cmd)

	slog.InfoContext(ctx, "Teams command refused: no SolidPing user mapping for Teams senders",
		"command", cmd.Command, "subcommand", cmd.Subcommand, "tenant_id", activity.TenantID())

	where := "the SolidPing dashboard"
	if url := h.dashURL(ctx, activity, path); url != "" {
		where = fmt.Sprintf("[the SolidPing dashboard](%s)", url)
	}

	return h.replyCard(ctx, activity, "SolidPing cannot "+action+" from Microsoft Teams", SimpleCard(
		"🔒 SolidPing cannot "+action+" from Microsoft Teams",
		"SolidPing cannot tell which SolidPing user you are in Teams yet, so it cannot "+action+
			" on your behalf. Do it in "+where+" instead.",
		CardColorWarning))
}

// dashURL is the org's dashboard page at path, or "" when the tenant is not
// linked or no base URL is configured.
func (h *Handler) dashURL(ctx context.Context, activity *Activity, path string) string {
	cfg := h.svc.cfg
	if cfg == nil || cfg.Server.BaseURL == "" {
		return ""
	}

	org, err := h.svc.orgForTenant(ctx, activity.TenantID())
	if err != nil || org == nil {
		return ""
	}

	return strings.TrimRight(cfg.Server.BaseURL, "/") + config.DashboardBasePath + "/orgs/" + org.Slug + path
}

// isTenantError reports whether err is a routing failure replyTenantError
// explains (unlinked, uninstalled, disallowed or ambiguous tenant).
func isTenantError(err error) bool {
	return errors.Is(err, ErrTenantNotLinked) || errors.Is(err, ErrUninstalled) ||
		errors.Is(err, ErrTenantNotAllowed) || errors.Is(err, ErrAmbiguousTenant) ||
		errors.Is(err, ErrConnectionNotFound)
}
