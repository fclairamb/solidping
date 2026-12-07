package incidents

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
)

// Declared incidents (spec 2026-11-29-04): a human opens an incident that no
// check failure produced ("payments are slow, customers complain"). It may
// cover any number of checks and check groups (spec 2026-12-07-01), or none;
// the check pipeline never matches, bumps or auto-resolves it
// (FindActiveIncidentByCheckUID filters on source = check), so only a human
// resolves it. The automatic incidents of the checks it covers attach to it
// and stop paging (coverage.go).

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
	// ErrTooManyTargets is returned when a declared incident would cover more
	// than models.MaxIncidentTargets checks and check groups.
	ErrTooManyTargets = errors.New("a declared incident covers at most 50 checks and check groups")
)

// DeclareIncidentRequest carries a human-declared incident.
type DeclareIncidentRequest struct {
	Title       string
	Severity    string // critical | major | minor; empty means major
	Description string
	// Check and CheckGroup are optional UIDs or slugs, merged into Checks and
	// CheckGroups (spec 2026-12-07-01): a declared incident covers any number
	// of checks and check groups, up to models.MaxIncidentTargets.
	Check       string
	CheckGroup  string
	Checks      []string
	CheckGroups []string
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

	resolved, err := s.resolveTargetRefs(ctx, orgUID,
		mergeRefs(req.Check, req.Checks), mergeRefs(req.CheckGroup, req.CheckGroups))
	if err != nil {
		return nil, err
	}

	if len(resolved.checks)+len(resolved.groups) > models.MaxIncidentTargets {
		return nil, ErrTooManyTargets
	}

	// The legacy column names the check only when it is the one target
	// (spec 2026-12-07-01); check_group_uid is no longer written for a
	// declared incident: the target row carries the group.
	singleCheck := resolved.singleCheck()

	checkUID := ""
	if singleCheck != nil {
		checkUID = singleCheck.UID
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

	targets := resolved.rows(orgUID, incident.UID, optionalUID(req.ActorUID))

	if err := s.db.CreateIncidentWithTargets(ctx, incident, targets); err != nil {
		return nil, fmt.Errorf("failed to create incident: %w", err)
	}

	if req.BeforeNotify != nil {
		req.BeforeNotify(ctx, incident)
	}

	payload := declaredCreatedPayload(req, incident, singleCheck, severity)
	payload[payloadKeyTargets] = resolved.payload()

	if err := s.emitEvent(ctx, orgUID, models.EventTypeIncidentCreated, incident, payload); err != nil {
		slog.WarnContext(ctx, "Failed to emit declared incident event",
			"incident_uid", incident.UID, "error", err)
	}

	// The automatic incidents already open on the covered checks stop paging
	// (spec 2026-12-07-01, Decision 2).
	s.attachCoveredIncidents(ctx, incident, targets)

	// A declared incident on exactly one check follows that check's
	// auto-publish policy. One with several targets, a group or none is
	// published by hand from the dashboard, if at all (Decision 9).
	if singleCheck != nil {
		s.publishOpened(ctx, incident)
	}

	slog.InfoContext(ctx, "Incident declared",
		"incident_uid", incident.UID, "via", req.Via, "check_uid", checkUID, "targets", len(targets))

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

// IncidentSeverity returns a declared incident's severity, "" for others.
func IncidentSeverity(incident *models.Incident) string {
	if incident == nil || incident.Details == nil {
		return ""
	}

	severity, _ := incident.Details[detailsKeySeverity].(string)

	return severity
}

// declaredChannels is where a declared incident is heard: the union of its
// covered checks' channels, else the org's default channels (spec
// 2026-12-07-01, Decision 5).
func (s *Service) declaredChannels(ctx context.Context, incident *models.Incident) []*models.Integration {
	conns, err := jobtypes.IncidentChannels(ctx, s.db, incident)
	if err != nil {
		slog.WarnContext(ctx, "Failed to load the channels of a declared incident",
			"incidentUid", incident.UID, "error", err)

		return nil
	}

	return conns
}

// queueDeclaredNotifications is queueNotifications for a declared incident.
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
