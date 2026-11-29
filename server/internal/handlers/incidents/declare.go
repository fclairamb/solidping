package incidents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Declared incidents (spec 2026-11-29-04): a human opens an incident that no
// check failure produced ("payments are slow, customers complain"). It may
// name a check or a check group, or nothing at all; the check pipeline never
// matches, bumps or auto-resolves it (FindActiveIncidentByCheckUID filters on
// source = check), so only a human resolves it.

// Severity levels a declared incident accepts. Stored in the incident details
// under detailsKeySeverity: incidents have no severity column, and check
// incidents carry none.
const (
	SeverityCritical = "critical"
	SeverityMajor    = "major"
	SeverityMinor    = "minor"

	detailsKeySeverity   = "severity"
	detailsKeyDeclaredBy = "declared_by"
	payloadKeySource     = "source"
	payloadKeySeverity   = "severity"

	// MaxDeclaredTitleLength bounds a declared incident's title. Long enough
	// for a sentence, short enough for a Slack header block (150 chars).
	MaxDeclaredTitleLength = 150
	// MaxDeclaredDescriptionLength bounds its description.
	MaxDeclaredDescriptionLength = 3000
)

var (
	// ErrDeclareTitleRequired is returned when a declared incident has no title.
	ErrDeclareTitleRequired = errors.New("a declared incident needs a title")
	// ErrDeclareTitleTooLong is returned when the title exceeds MaxDeclaredTitleLength.
	ErrDeclareTitleTooLong = errors.New("the title is too long")
	// ErrDeclareDescriptionTooLong is returned when the description exceeds
	// MaxDeclaredDescriptionLength.
	ErrDeclareDescriptionTooLong = errors.New("the description is too long")
	// ErrDeclareInvalidSeverity is returned for a severity outside critical | major | minor.
	ErrDeclareInvalidSeverity = errors.New("severity must be critical, major or minor")
	// ErrDeclareCheckNotFound is returned when the named check does not exist.
	ErrDeclareCheckNotFound = errors.New("check not found")
	// ErrDeclareGroupNotFound is returned when the named check group does not exist.
	ErrDeclareGroupNotFound = errors.New("check group not found")
	// ErrDeclareGroupBusy is returned when the named group already has an open
	// incident: an org has at most one active incident per check group.
	ErrDeclareGroupBusy = errors.New("this check group already has an open incident")
)

// DeclareIncidentRequest carries a human-declared incident.
type DeclareIncidentRequest struct {
	Title       string
	Severity    string // critical | major | minor; empty means major
	Description string
	// Check and CheckGroup are optional UIDs or slugs.
	Check      string
	CheckGroup string
	// ActorUID is the SolidPing user declaring it. The chat paths require it
	// and check it against the user's org role.
	ActorUID string
	Via      string // "web" | "slack" | "api"
	// Slack attribution, set by the Slack paths.
	SlackUserID   string
	SlackUsername string
	// BeforeNotify, when set, runs after the incident row exists and before
	// its notifications are queued. The Slack declare path posts the incident
	// message into the invoking channel there, so the Slack sender finds that
	// message (and threads under it) instead of racing it with a second post.
	BeforeNotify func(ctx context.Context, incident *models.Incident)
}

// NormalizeSeverity maps an empty severity to major and validates the rest.
func NormalizeSeverity(severity string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(severity)) {
	case "", SeverityMajor:
		return SeverityMajor, nil
	case SeverityCritical:
		return SeverityCritical, nil
	case SeverityMinor:
		return SeverityMinor, nil
	default:
		return "", ErrDeclareInvalidSeverity
	}
}

// DeclareIncident opens a declared incident. Accepts the org slug.
func (s *Service) DeclareIncident(
	ctx context.Context, orgSlug string, req *DeclareIncidentRequest,
) (*models.Incident, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	// The HTTP route's RequireOrgWrite middleware already enforced the role.
	return s.declareIncident(ctx, org.UID, req)
}

// DeclareIncidentFromChat is the org-UID variant the chat integrations use.
// The actor is the SolidPing user the chat identity is linked to, and must be
// a live member at role `user` or above, exactly as the dashboard requires.
func (s *Service) DeclareIncidentFromChat(
	ctx context.Context, orgUID string, req *DeclareIncidentRequest,
) (*models.Incident, error) {
	if err := s.requireChatWriter(ctx, orgUID, req.ActorUID); err != nil {
		return nil, err
	}

	return s.declareIncident(ctx, orgUID, req)
}

func (s *Service) declareIncident(
	ctx context.Context, orgUID string, req *DeclareIncidentRequest,
) (*models.Incident, error) {
	title, description, severity, err := validateDeclaration(req)
	if err != nil {
		return nil, err
	}

	check, group, err := s.resolveDeclaredTarget(ctx, orgUID, req)
	if err != nil {
		return nil, err
	}

	checkUID := ""
	if check != nil {
		checkUID = check.UID
	}

	incident := models.NewIncident(orgUID, checkUID, s.clock.Now(), title)
	incident.Source = models.IncidentSourceDeclared
	incident.Details[detailsKeySeverity] = severity
	if req.ActorUID != "" {
		incident.Details[detailsKeyDeclaredBy] = req.ActorUID
	}

	if description != "" {
		incident.Description = &description
	}

	if group != nil {
		incident.CheckGroupUID = &group.UID
	}

	if err := s.db.CreateIncident(ctx, incident); err != nil {
		if group != nil && isUniqueViolation(err) {
			return nil, ErrDeclareGroupBusy
		}

		return nil, fmt.Errorf("failed to create incident: %w", err)
	}

	if req.BeforeNotify != nil {
		req.BeforeNotify(ctx, incident)
	}

	payload := declaredCreatedPayload(req, incident, check, severity)
	if err := s.emitEvent(ctx, orgUID, models.EventTypeIncidentCreated, incident, payload); err != nil {
		slog.WarnContext(ctx, "Failed to emit declared incident event",
			"incident_uid", incident.UID, "error", err)
	}

	// A declared incident on a check follows that check's auto-publish policy.
	// One without a check has no status-page resource to match: it is
	// published by hand from the dashboard, if at all.
	if check != nil {
		s.publishOpened(ctx, incident)
	}

	slog.InfoContext(ctx, "Incident declared",
		"incident_uid", incident.UID, "via", req.Via, "check_uid", checkUID)

	return incident, nil
}

// declaredCreatedPayload is the incident.created payload of a declaration.
func declaredCreatedPayload(
	req *DeclareIncidentRequest, incident *models.Incident, check *models.Check, severity string,
) models.JSONMap {
	payload := models.JSONMap{
		keyCheckUID:        incident.CheckUID,
		keyStartedAt:       incident.StartedAt,
		payloadKeyVia:      req.Via,
		payloadKeySource:   models.IncidentSourceDeclared,
		payloadKeySeverity: severity,
	}

	if req.ActorUID != "" {
		payload[payloadKeyActorUID] = req.ActorUID
	}

	if check != nil {
		payload[keyCheckSlug] = check.Slug
		payload[keyCheckName] = check.Name
	}

	if req.SlackUserID != "" {
		payload[payloadKeyAckSlackUserID] = req.SlackUserID
		payload[payloadKeyAckSlackUsername] = req.SlackUsername
	}

	return payload
}

func validateDeclaration(req *DeclareIncidentRequest) (string, string, string, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return "", "", "", ErrDeclareTitleRequired
	}

	if len([]rune(title)) > MaxDeclaredTitleLength {
		return "", "", "", ErrDeclareTitleTooLong
	}

	description := strings.TrimSpace(req.Description)
	if len([]rune(description)) > MaxDeclaredDescriptionLength {
		return "", "", "", ErrDeclareDescriptionTooLong
	}

	severity, err := NormalizeSeverity(req.Severity)
	if err != nil {
		return "", "", "", err
	}

	return title, description, severity, nil
}

// resolveDeclaredTarget resolves the optional check and check group.
func (s *Service) resolveDeclaredTarget(
	ctx context.Context, orgUID string, req *DeclareIncidentRequest,
) (*models.Check, *models.CheckGroup, error) {
	var (
		check *models.Check
		group *models.CheckGroup
	)

	if ref := strings.TrimSpace(req.Check); ref != "" {
		found, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, ref)
		if err != nil || found == nil {
			return nil, nil, ErrDeclareCheckNotFound
		}

		check = found
	}

	if ref := strings.TrimSpace(req.CheckGroup); ref != "" {
		found, err := s.db.GetCheckGroupByUidOrSlug(ctx, orgUID, ref)
		if err != nil || found == nil {
			return nil, nil, ErrDeclareGroupNotFound
		}

		group = found
	}

	return check, group, nil
}

// isUniqueViolation recognizes a unique-index violation on both engines.
func isUniqueViolation(err error) bool {
	msg := strings.ToLower(err.Error())

	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}

// declaredChannels is where a declared incident without a check is heard:
// the org's default channels, the ones a new check would be wired to.
func (s *Service) declaredChannels(ctx context.Context, incident *models.Incident) []*models.Integration {
	conns, err := s.db.ListDefaultChannels(ctx, incident.OrganizationUID)
	if err != nil {
		slog.WarnContext(ctx, "Failed to load default channels for a declared incident",
			"incidentUid", incident.UID, "error", err)

		return nil
	}

	return conns
}

// queueDeclaredNotifications is queueNotifications for a declared incident
// without a check.
func (s *Service) queueDeclaredNotifications(
	ctx context.Context, orgUID string, incident *models.Incident, eventType models.EventType,
) {
	for _, conn := range s.declaredChannels(ctx, incident) {
		if !conn.Enabled {
			continue
		}

		s.enqueueNotificationJob(ctx, orgUID, conn, incident.UID, eventType, nil)
	}
}

// IncidentSeverity returns a declared incident's severity, "" for others.
func IncidentSeverity(incident *models.Incident) string {
	if incident == nil || incident.Details == nil {
		return ""
	}

	severity, _ := incident.Details[detailsKeySeverity].(string)

	return severity
}
