package incidents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Chat-ops lifecycle actions beyond acknowledge and comment (spec
// 2026-11-29-04): resolve and status update from Slack. Each one runs as the
// SolidPing user the Slack identity is linked to, with that user's org role
// (requireChatWriter), and records both that user and the Slack author with
// `via: slack` — the same audit trail as the dashboard.

// Status values a chat update can carry. They are the narrative kinds of a
// status-page update, so a published incident's update keeps its meaning.
const (
	UpdateStatusInvestigating = string(models.StatusUpdateKindInvestigating)
	UpdateStatusIdentified    = string(models.StatusUpdateKindIdentified)
	UpdateStatusMonitoring    = string(models.StatusUpdateKindMonitoring)
)

// ErrInvalidUpdateStatus is returned for a status outside investigating |
// identified | monitoring.
var ErrInvalidUpdateStatus = errors.New("status must be investigating, identified or monitoring")

// PublicationUpdater is the optional half of the publication hook that
// appends a narrative update to an incident's live status-page publications.
// The incidentpublications service implements it; a hook that does not (tests,
// or no status pages) just skips that half.
type PublicationUpdater interface {
	// AppendIncidentUpdate appends body to every unresolved publication of
	// the incident and returns the names of the status pages it reached.
	AppendIncidentUpdate(
		ctx context.Context, incident *models.Incident, actorUID string,
		kind models.StatusUpdateKind, body string,
	) ([]string, error)
}

// ChatActor is models.ChatActor, aliased for the callers of this package.
type ChatActor = models.ChatActor

// ResolveIncidentFromSlack resolves an incident from a Slack button, modal or
// `/solidping resolve`. Idempotent, like the dashboard path.
func (s *Service) ResolveIncidentFromSlack(
	ctx context.Context, orgUID, incidentUID string, actor ChatActor, note string,
) (*models.Incident, error) {
	if err := s.requireChatWriter(ctx, orgUID, actor.UserUID); err != nil {
		return nil, err
	}

	return s.resolveIncidentByOrgUID(ctx, orgUID, &ResolveIncidentRequest{
		IncidentUID:   incidentUID,
		ActorUID:      actor.UserUID,
		Note:          strings.TrimSpace(note),
		Via:           CommentSourceSlack,
		SlackUserID:   actor.SlackUserID,
		SlackUsername: actor.SlackUsername,
	})
}

// NormalizeUpdateStatus maps an empty status to investigating and validates
// the rest.
func NormalizeUpdateStatus(status string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "", UpdateStatusInvestigating:
		return UpdateStatusInvestigating, nil
	case UpdateStatusIdentified:
		return UpdateStatusIdentified, nil
	case UpdateStatusMonitoring:
		return UpdateStatusMonitoring, nil
	default:
		return "", ErrInvalidUpdateStatus
	}
}

// PostIncidentUpdateFromSlack records a status update: an incident comment
// through the usual comment fan-out, plus a narrative update on every status
// page the incident is published to. Returns the comment event and the names
// of the status pages the update reached (empty when it is not published).
func (s *Service) PostIncidentUpdateFromSlack(
	ctx context.Context, orgUID, incidentUID string, actor ChatActor, status, text string,
) (*models.Event, []string, error) {
	if err := s.requireChatWriter(ctx, orgUID, actor.UserUID); err != nil {
		return nil, nil, err
	}

	status, err := NormalizeUpdateStatus(status)
	if err != nil {
		return nil, nil, err
	}

	text = strings.TrimSpace(text)
	if text == "" {
		return nil, nil, ErrCommentEmpty
	}

	comment, err := s.addCommentByOrgUID(ctx, orgUID, &AddCommentRequest{
		IncidentUID:   incidentUID,
		Text:          fmt.Sprintf("Update (%s): %s", status, text),
		Source:        CommentSourceSlack,
		ActorUID:      actor.UserUID,
		SlackUserID:   actor.SlackUserID,
		SlackUserName: actor.SlackUsername,
		SlackTeamID:   actor.SlackTeamID,
	})
	if err != nil {
		return nil, nil, err
	}

	updater, ok := s.publications.(PublicationUpdater)
	if !ok || updater == nil {
		return comment, nil, nil
	}

	incident, err := s.db.GetIncident(ctx, orgUID, incidentUID)
	if err != nil {
		return comment, nil, nil //nolint:nilerr // the comment is recorded; the publication half is best-effort
	}

	pages, err := updater.AppendIncidentUpdate(ctx, incident, actor.UserUID, models.StatusUpdateKind(status), text)
	if err != nil {
		slog.WarnContext(ctx, "Failed to append the update to the status pages",
			"incident_uid", incidentUID, "error", err)
	}

	return comment, pages, nil
}

// DeclareIncidentFromSlack declares an incident from the Slack modal. check is
// the form's "check or check group" field. The
// actor must be linked to a member at role `user` or above. beforeNotify runs
// once the row exists and before any notification is queued (see
// DeclareIncidentRequest.BeforeNotify).
func (s *Service) DeclareIncidentFromSlack(
	ctx context.Context, orgUID string, actor ChatActor, title, severity, description, check string,
	beforeNotify func(ctx context.Context, incident *models.Incident),
) (*models.Incident, error) {
	// The Slack form has one "check or check group" field: a slug that names
	// no check but names a group is the group.
	checkRef, groupRef := strings.TrimSpace(check), ""
	if checkRef != "" {
		if found, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, checkRef); err != nil || found == nil {
			if group, grpErr := s.db.GetCheckGroupByUidOrSlug(ctx, orgUID, checkRef); grpErr == nil && group != nil {
				checkRef, groupRef = "", checkRef
			}
		}
	}

	return s.DeclareIncidentFromChat(ctx, orgUID, &DeclareIncidentRequest{
		Title:         title,
		Severity:      severity,
		Description:   description,
		Check:         checkRef,
		CheckGroup:    groupRef,
		ActorUID:      actor.UserUID,
		Via:           CommentSourceSlack,
		SlackUserID:   actor.SlackUserID,
		SlackUsername: actor.SlackUsername,
		BeforeNotify:  beforeNotify,
	})
}
