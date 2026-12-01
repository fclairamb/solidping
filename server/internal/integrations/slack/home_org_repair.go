package slack

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// createdFromSlackWindow bounds the gap between an org's creation and its
// Slack home-org link for the org to count as "created from Slack":
// findOrCreateOrganizationByTeamID writes both back to back.
const createdFromSlackWindow = time.Minute

// RepairSplitHomeOrgs re-points the home org of Slack workspaces split across
// orgs before spec 2026-11-30-02: an org-scoped install connected the
// workspace to an org without recording it as home org, then a public install
// created a second org from Slack and recorded THAT one, so every command and
// event went to the empty duplicate.
//
// A team is repaired only when all of these hold: its home org was created
// from Slack, after another org already had a connection for the team, it has
// a connection of its own, and it has no checks. Its home-org link then moves
// to the org holding the oldest connection. Nothing is deleted: the duplicate
// org, its connection and its user stay for a human to remove. Idempotent —
// a repaired team no longer matches. Returns the number of repaired teams.
func (s *Service) RepairSplitHomeOrgs(ctx context.Context) (int, error) {
	slackType := models.ConnectionTypeSlack

	conns, err := s.db.ListChannels(ctx, &models.ListIntegrationsFilter{Type: &slackType})
	if err != nil {
		return 0, fmt.Errorf("list slack connections: %w", err)
	}

	seen := make(map[string]struct{}, len(conns))
	repaired := 0

	for _, conn := range conns {
		teamID, _ := conn.Settings[settingsKeyTeamID].(string)
		if teamID == "" {
			continue
		}

		if _, ok := seen[teamID]; ok {
			continue
		}

		seen[teamID] = struct{}{}

		done, repairErr := s.repairTeamHomeOrg(ctx, teamID)
		if repairErr != nil {
			slog.WarnContext(ctx, "Failed to check a Slack workspace for a split home organization",
				"team_id", teamID, "error", repairErr)

			continue
		}

		if done {
			repaired++
		}
	}

	return repaired, nil
}

// repairTeamHomeOrg applies RepairSplitHomeOrgs to one team, reporting
// whether its home org was re-pointed.
func (s *Service) repairTeamHomeOrg(ctx context.Context, teamID string) (bool, error) {
	provider, err := s.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, teamID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}

		return false, fmt.Errorf("get organization provider: %w", err)
	}

	oldestOrg, oldestConn, err := s.oldestConnection(ctx, teamID)
	if err != nil || oldestOrg == nil || oldestOrg.UID == provider.OrganizationUID {
		return false, err
	}

	match, err := s.isSplitDuplicateHome(ctx, provider, teamID, oldestConn)
	if err != nil || !match {
		return false, err
	}

	// The oldest connection's team_id is only data: the home org moves to its
	// org only when its bot token belongs to the workspace.
	if !s.connectionHoldsTeam(ctx, oldestConn, teamID) {
		slog.WarnContext(ctx, "Not re-pointing a split Slack workspace: the oldest connection's token "+
			"does not belong to the workspace",
			"team_id", teamID,
			"connection_uid", oldestConn.UID,
			"org_uid", oldestConn.OrganizationUID,
		)

		return false, nil
	}

	if err := s.db.DeleteOrganizationProvider(ctx, provider.UID); err != nil {
		return false, fmt.Errorf("delete organization provider: %w", err)
	}

	moved := models.NewOrganizationProvider(oldestOrg.UID, models.ProviderTypeSlack, teamID)
	moved.ProviderName = provider.ProviderName

	if err := s.db.CreateOrganizationProvider(ctx, moved); err != nil && !db.IsUniqueViolation(err) {
		return false, fmt.Errorf("create organization provider: %w", err)
	}

	slog.InfoContext(ctx, "Re-pointed a split Slack workspace to the organization that connected it first",
		"team_id", teamID,
		"from_org_uid", provider.OrganizationUID,
		"to_org_uid", oldestOrg.UID,
	)

	// Both orgs see the move in their audit log: the new home gained what
	// arms workspace auto-join, the old one lost it.
	systemCtx := audit.WithActor(ctx, audit.Actor{Type: models.ActorTypeSystem})
	for _, orgUID := range []string{oldestOrg.UID, provider.OrganizationUID} {
		s.recordHomeOrgAudit(systemCtx, orgUID, teamID, provider.ProviderName,
			homeOrgActionRepointed, provider.OrganizationUID)
	}

	return true, nil
}

// isSplitDuplicateHome reports whether the home org behind provider is the
// empty duplicate a public install created from Slack after oldestConn's org
// had connected the team.
func (s *Service) isSplitDuplicateHome(
	ctx context.Context, provider *models.OrganizationProvider, teamID string, oldestConn *models.Integration,
) (bool, error) {
	home, err := s.db.GetOrganization(ctx, provider.OrganizationUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}

		return false, fmt.Errorf("get home organization: %w", err)
	}

	// Created from Slack: the link was written right after the org.
	gap := provider.CreatedAt.Sub(home.CreatedAt)
	if gap < 0 || gap > createdFromSlackWindow {
		return false, nil
	}

	// Created after another org already had a connection for the team.
	if !home.CreatedAt.After(oldestConn.CreatedAt) {
		return false, nil
	}

	if _, connErr := s.db.GetChannelByPropertyForOrg(
		ctx, home.UID, string(models.ConnectionTypeSlack), "team_id", teamID,
	); connErr != nil {
		if errors.Is(connErr, sql.ErrNoRows) {
			return false, nil
		}

		return false, fmt.Errorf("get home org connection: %w", connErr)
	}

	all := "all"

	_, total, err := s.db.ListChecks(ctx, home.UID, &models.ListChecksFilter{Internal: &all, Limit: 1})
	if err != nil {
		return false, fmt.Errorf("count home org checks: %w", err)
	}

	return total == 0, nil
}

// ReportSplitHomeOrgRepair runs RepairSplitHomeOrgs at boot and logs the
// outcome. Best-effort: a failure only means routing stays as it was.
func (s *Service) ReportSplitHomeOrgRepair(ctx context.Context) {
	repaired, err := s.RepairSplitHomeOrgs(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Slack split home organization repair failed", "error", err)

		return
	}

	if repaired > 0 {
		slog.InfoContext(ctx, "Repaired Slack workspaces split across organizations", "teams", repaired)
	}
}
