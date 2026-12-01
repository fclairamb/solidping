package slack

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
)

// completeMemberInstall finishes an org-scoped install started from the
// dashboard by an authenticated member (spec 2026-11-30-02).
//
// Unlike the public install it never resolves a SolidPing user from the Slack
// email: the member who clicked is the installer, whatever email their Slack
// identity carries. So no user is created, no membership request is filed and
// no session is minted — the browser still holds the member's session, and
// OAuthCallback redirects straight to the connection.
func (s *Service) completeMemberInstall(
	ctx context.Context, code, targetOrgSlug, targetChannelUID, installUserUID string,
) (*OAuthResult, error) {
	// Re-checked at callback time: the state lives for installStateTTL, and
	// the member may have left the org or been demoted meanwhile. Checked
	// before the code exchange, so a rejected install changes nothing.
	org, user, isAdmin, err := s.authorizeMemberInstall(ctx, targetOrgSlug, installUserUID)
	if err != nil {
		return nil, err
	}

	oauthResp, userInfo, err := s.exchangeCodeAndFetchUser(ctx, code)
	if err != nil {
		return nil, err
	}

	teamName := userInfo.SlackTeamName
	if teamName == "" {
		teamName = oauthResp.Team.Name
	}

	// Best-effort: the identity link only maps Slack mentions to the member.
	// A failure must not lose the bot credentials Slack just granted.
	if linkErr := s.linkInstallerIdentity(ctx, user, userInfo, oauthResp.Team.ID, teamName); linkErr != nil {
		slog.WarnContext(ctx, "Failed to link the installer's Slack identity",
			"user_uid", user.UID, "slack_user_id", userInfo.Sub, "error", linkErr)
	}

	var connUID string
	if targetChannelUID != "" {
		connUID, err = s.updateExistingChannel(ctx, targetChannelUID, oauthResp)
	} else {
		connUID, err = s.createOrUpdateConnection(ctx, org.UID, oauthResp)
	}

	if err != nil {
		return nil, err
	}

	// Record the home org so inbound commands and events route here, and so
	// a later public install of the same workspace reuses this org instead of
	// creating a duplicate. The home org is what Slack workspace auto-join
	// trusts (join rule 4), so only an org admin may set it (security finding
	// BC6): a `user`-role install still connects the workspace and keeps its
	// bot token, but arms nothing. Best-effort: without a home org, routing
	// falls back to the oldest connection.
	if isAdmin {
		actorCtx := audit.WithUser(ctx, user.UID, models.ActorTypeUser)
		if homeErr := s.ensureHomeOrg(actorCtx, org.UID, oauthResp.Team.ID, teamName); homeErr != nil {
			slog.WarnContext(ctx, "Failed to record the Slack workspace's home organization",
				"org_uid", org.UID, "team_id", oauthResp.Team.ID, "error", homeErr)
		}
	} else {
		slog.InfoContext(ctx, "Slack workspace home organization not recorded: the installer is not an org admin",
			"org_uid", org.UID, "user_uid", user.UID, "team_id", oauthResp.Team.ID)
	}

	s.runIdentitySync(ctx, org.Slug, connUID)

	slog.InfoContext(ctx, "Slack org-scoped install completed for member",
		"org_uid", org.UID,
		"user_uid", user.UID,
		"team_id", oauthResp.Team.ID,
		"connection_uid", connUID,
	)

	return &OAuthResult{
		ConnectionUID: connUID,
		ChannelUID:    resolveResultChannelUID(targetChannelUID, targetOrgSlug, connUID),
		OrgSlug:       org.Slug,
		UserUID:       user.UID,
		KeepSession:   true,
	}, nil
}

// authorizeMemberInstall resolves the org and the installing member of an
// org-scoped install and checks the member may still manage the org's
// integrations: a live user who is a super admin, or a member of the org with
// at least the `user` role (the role RequireOrgWrite demands to mint the URL).
// isAdmin reports whether the member may also make the workspace the org's
// home workspace: a super admin or an org admin (or owner).
func (s *Service) authorizeMemberInstall(
	ctx context.Context, orgSlug, userUID string,
) (*models.Organization, *models.User, bool, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, fmt.Errorf("%w: organization not found", ErrInstallNotAuthorized)
		}

		return nil, nil, false, fmt.Errorf("get organization: %w", err)
	}

	user, err := s.db.GetUser(ctx, userUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, fmt.Errorf("%w: installing user not found", ErrInstallNotAuthorized)
		}

		return nil, nil, false, fmt.Errorf("get installing user: %w", err)
	}

	if user.SuperAdmin {
		return org, user, true, nil
	}

	member, err := s.db.GetMemberByUserAndOrg(ctx, user.UID, org.UID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, false, fmt.Errorf("%w: installing user is not a member", ErrInstallNotAuthorized)
		}

		return nil, nil, false, fmt.Errorf("get membership: %w", err)
	}

	if !member.Role.AtLeast(models.MemberRoleUser) {
		return nil, nil, false, fmt.Errorf("%w: role %q cannot manage integrations", ErrInstallNotAuthorized, member.Role)
	}

	return org, user, member.Role.AtLeast(models.MemberRoleAdmin), nil
}

// linkInstallerIdentity links the Slack user to the installing member when
// that Slack user is linked to nobody (after healing a link to a deleted
// user). A Slack user already linked to another live account is left
// untouched: an account is never re-linked silently.
//
// The link is only made when the Slack identity's verified email is the
// member's verified email (security finding BC5, defense in depth): whoever
// completed the consent is then provably the member. Otherwise the member can
// still link from Account → Notifications.
func (s *Service) linkInstallerIdentity(
	ctx context.Context, user *models.User, userInfo *OpenIDUserInfo, teamID, teamName string,
) error {
	if userInfo == nil || userInfo.Sub == "" {
		return nil
	}

	slackUserID := userInfo.Sub

	if !sameVerifiedEmail(user, userInfo) {
		slog.InfoContext(ctx, "Slack identity email does not match the installing member's, not linked",
			"slack_user_id", slackUserID, "installer_user_uid", user.UID)

		return nil
	}

	link, err := s.db.GetUserProviderByProviderID(ctx, models.ProviderTypeSlack, slackUserID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("get user provider: %w", err)
	}

	if err == nil && link != nil {
		linked, resolveErr := auth.ResolveLinkedUser(ctx, s.db, models.ProviderTypeSlack, slackUserID, link)
		if resolveErr != nil {
			return resolveErr
		}

		if linked != nil {
			if linked.UID != user.UID {
				slog.InfoContext(ctx, "Slack identity already linked to another user, left untouched",
					"slack_user_id", slackUserID,
					"linked_user_uid", linked.UID,
					"installer_user_uid", user.UID,
				)
			}

			return nil
		}
	}

	provider := models.NewUserProvider(user.UID, models.ProviderTypeSlack, slackUserID)
	provider.Metadata = models.JSONMap{
		settingsKeyTeamID:   teamID,
		metadataKeyTeamName: teamName,
	}

	if err := s.db.CreateUserProvider(ctx, provider); err != nil {
		return fmt.Errorf("create user provider: %w", err)
	}

	slog.InfoContext(ctx, "Linked Slack identity to installing member",
		"user_uid", user.UID, "slack_user_id", slackUserID)

	return nil
}

// sameVerifiedEmail reports whether the Slack identity carries a verified
// email equal (case-insensitively) to the member's verified email.
func sameVerifiedEmail(user *models.User, userInfo *OpenIDUserInfo) bool {
	if !userInfo.EmailVerified || user.EmailVerifiedAt == nil {
		return false
	}

	slackEmail := strings.TrimSpace(userInfo.Email)
	if slackEmail == "" {
		return false
	}

	return strings.EqualFold(slackEmail, strings.TrimSpace(user.Email))
}

// ensureHomeOrg records orgUID as the home org of the Slack team when the team
// has none. An existing live home org is never overwritten; a link pointing
// at a deleted org is healed first. The partial unique index
// idx_org_providers_type_id makes it race-safe: when a concurrent install
// recorded one first, its row is kept.
func (s *Service) ensureHomeOrg(ctx context.Context, orgUID, teamID, teamName string) error {
	existing, err := s.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, teamID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("get organization provider: %w", err)
	}

	if err == nil && existing != nil {
		home, resolveErr := auth.ResolveLinkedOrganization(ctx, s.db, models.ProviderTypeSlack, teamID, existing)
		if resolveErr != nil {
			return resolveErr
		}

		if home != nil {
			return nil
		}
	}

	provider := models.NewOrganizationProvider(orgUID, models.ProviderTypeSlack, teamID)
	provider.ProviderName = teamName

	if err := s.db.CreateOrganizationProvider(ctx, provider); err != nil {
		if db.IsUniqueViolation(err) {
			return nil
		}

		return fmt.Errorf("create organization provider: %w", err)
	}

	slog.InfoContext(ctx, "Recorded Slack workspace home organization",
		"org_uid", orgUID, "team_id", teamID)

	s.recordHomeOrgAudit(ctx, orgUID, teamID, teamName, homeOrgActionRecorded, "")

	return nil
}

// oldestConnectedOrg returns the live org holding the oldest Slack connection
// for teamID whose bot token Slack attests belongs to teamID, or (nil, nil)
// when no such connection exists. A connection's team_id setting alone never
// picks an org: only a token granted by an OAuth exchange for the workspace
// proves the org installed it.
func (s *Service) oldestConnectedOrg(ctx context.Context, teamID string) (*models.Organization, error) {
	conns, err := s.db.ListChannelsByProperty(ctx, string(models.ConnectionTypeSlack), "team_id", teamID)
	if err != nil {
		return nil, fmt.Errorf("list slack connections: %w", err)
	}

	for _, conn := range conns {
		org, orgErr := s.db.GetOrganization(ctx, conn.OrganizationUID)
		if orgErr != nil {
			if errors.Is(orgErr, sql.ErrNoRows) {
				continue
			}

			return nil, fmt.Errorf("get organization: %w", orgErr)
		}

		if s.connectionHoldsTeam(ctx, conn, teamID) {
			return org, nil
		}
	}

	return nil, nil //nolint:nilnil // (nil, nil) means no genuine connection, as documented.
}

// oldestConnection returns the live org holding the oldest Slack connection
// for teamID and that connection, whatever its token; (nil, nil, nil) when
// the team is connected nowhere.
func (s *Service) oldestConnection(
	ctx context.Context, teamID string,
) (*models.Organization, *models.Integration, error) {
	conns, err := s.db.ListChannelsByProperty(ctx, string(models.ConnectionTypeSlack), "team_id", teamID)
	if err != nil {
		return nil, nil, fmt.Errorf("list slack connections: %w", err)
	}

	for _, conn := range conns {
		org, orgErr := s.db.GetOrganization(ctx, conn.OrganizationUID)
		if orgErr == nil {
			return org, conn, nil
		}

		if !errors.Is(orgErr, sql.ErrNoRows) {
			return nil, nil, fmt.Errorf("get organization: %w", orgErr)
		}
	}

	return nil, nil, nil
}

// Audit actions of the Slack home-workspace link (security finding BC6).
const (
	homeOrgActionRecorded  = "slack_home_workspace_recorded"
	homeOrgActionRepointed = "slack_home_workspace_repointed"
	// homeOrgAuditField is the setting the event names as changed: the home
	// workspace link is what arms Slack workspace auto-join.
	homeOrgAuditField = "slack_home_workspace"
	// metadataKeyTeamName names the Slack workspace in link metadata and
	// audit payloads.
	metadataKeyTeamName = "team_name"
)

// recordHomeOrgAudit writes an org.settings_updated audit event in orgUID
// for a Slack home-workspace link being recorded or re-pointed, naming the
// team. The acting user comes from the context (audit.WithUser); fromOrgUID is
// the previous home org of a re-point.
func (s *Service) recordHomeOrgAudit(ctx context.Context, orgUID, teamID, teamName, action, fromOrgUID string) {
	extra := models.JSONMap{
		"action":            action,
		"team_id":           teamID,
		metadataKeyTeamName: teamName,
	}

	if fromOrgUID != "" {
		extra["from_org_uid"] = fromOrgUID
	}

	audit.Record(ctx, s.db, orgUID, models.EventTypeOrgSettingsUpdated,
		audit.Target{Type: "organization", UID: orgUID},
		audit.ChangePayload([]string{homeOrgAuditField}, nil, nil, extra))
}
