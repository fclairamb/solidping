package slack

import (
	"context"
	"log/slog"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// mismatchedTeamSweepTimeout bounds the boot-time sweep of
// ReportMismatchedTeamConnections.
const mismatchedTeamSweepTimeout = 5 * time.Minute

// connectionHoldsTeam reports whether conn's stored bot token belongs to
// teamID, as attested by Slack's auth.test. A connection's team_id setting is
// not proof of anything on its own; the token is, since only an OAuth
// exchange for the workspace grants it. Any failure (no token, unreadable
// token, Slack error) answers false.
func (s *Service) connectionHoldsTeam(ctx context.Context, conn *models.Integration, teamID string) bool {
	tokenTeam, err := s.connectionTokenTeam(ctx, conn)
	if err != nil {
		slog.WarnContext(ctx, "Could not verify which Slack workspace a connection's token belongs to",
			"team_id", teamID,
			"connection_uid", conn.UID,
			"org_uid", conn.OrganizationUID,
			"error", err,
		)

		return false
	}

	if tokenTeam != teamID {
		slog.WarnContext(ctx, "Slack connection's token belongs to another workspace than its team_id",
			"team_id", teamID,
			"token_team_id", tokenTeam,
			"connection_uid", conn.UID,
			"org_uid", conn.OrganizationUID,
		)

		return false
	}

	return true
}

// connectionTokenTeam returns the workspace conn's bot token belongs to.
func (s *Service) connectionTokenTeam(ctx context.Context, conn *models.Integration) (string, error) {
	token, err := BotToken(ctx, s.creds, conn)
	if err != nil {
		return "", err
	}

	return s.newAPIClient(token).AuthTest(ctx)
}

// MismatchedTeamConnections lists the Slack connections whose team_id setting
// differs from the workspace their own bot token belongs to. Connections whose
// token cannot be checked (none stored, unreadable, Slack error) are skipped.
func (s *Service) MismatchedTeamConnections(ctx context.Context) ([]*models.Integration, error) {
	slackType := models.ConnectionTypeSlack

	conns, err := s.db.ListChannels(ctx, &models.ListIntegrationsFilter{Type: &slackType})
	if err != nil {
		return nil, err
	}

	var mismatched []*models.Integration

	for _, conn := range conns {
		if ctx.Err() != nil {
			return mismatched, ctx.Err()
		}

		teamID, _ := conn.Settings[settingsKeyTeamID].(string)
		if teamID == "" {
			continue
		}

		tokenTeam, tokenErr := s.connectionTokenTeam(ctx, conn)
		if tokenErr != nil || tokenTeam == "" {
			continue
		}

		if tokenTeam != teamID {
			mismatched = append(mismatched, conn)
		}
	}

	return mismatched, nil
}

// ReportMismatchedTeamConnections logs every Slack connection whose team_id
// does not match its own token's workspace, so an operator can find rows
// whose workspace identity was rewritten before it became server-owned.
// Logging only: nothing is changed or deleted.
func (s *Service) ReportMismatchedTeamConnections(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, mismatchedTeamSweepTimeout)
	defer cancel()

	mismatched, err := s.MismatchedTeamConnections(ctx)
	if err != nil {
		slog.WarnContext(ctx, "Slack connection workspace check did not complete", "error", err)
	}

	for _, conn := range mismatched {
		teamID, _ := conn.Settings[settingsKeyTeamID].(string)
		slog.WarnContext(ctx, "Slack connection's team_id does not match its token's workspace; "+
			"review and delete it if it was not installed through Slack",
			"team_id", teamID,
			"connection_uid", conn.UID,
			"org_uid", conn.OrganizationUID,
		)
	}
}
