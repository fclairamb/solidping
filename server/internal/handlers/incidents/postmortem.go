package incidents

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/realtime"
)

// Post-mortems (spec 2026-11-29-04): one markdown document per incident,
// stored on the incident row. A draft is a deterministic template built from
// the incident's timeline; root cause, impact and action items are left for
// humans to write.

// MaxPostmortemLength bounds a post-mortem, in characters.
const MaxPostmortemLength = 100_000

const (
	postmortemPlaceholder = "_To be written._"
	postmortemTimeLayout  = "2006-01-02 15:04 UTC"

	payloadKeyPostmortemAction = "action"
	postmortemActionDrafted    = "drafted"
	postmortemActionEdited     = "edited"
)

var (
	// ErrPostmortemNotResolved is returned when drafting a post-mortem for an
	// incident that is still open: the timeline is not finished yet.
	ErrPostmortemNotResolved = errors.New("the incident is not resolved yet")
	// ErrPostmortemTooLong is returned when a post-mortem exceeds MaxPostmortemLength.
	ErrPostmortemTooLong = errors.New("the post-mortem is too long")
)

// PostmortemDraftInput is everything the draft template reads. Kept free of
// the database so the template is tested from a fixture (golden file).
type PostmortemDraftInput struct {
	Incident *models.Incident
	// CheckName and GroupName name what the incident is about; empty when none.
	CheckName string
	GroupName string
	// Events is the incident's timeline, oldest first.
	Events []*models.Event
	// UserNames maps a SolidPing user UID to a display name.
	UserNames map[string]string
}

// RenderPostmortemDraft builds the markdown draft.
func RenderPostmortemDraft(input *PostmortemDraftInput) string {
	inc := input.Incident

	var out strings.Builder

	title := "Incident"
	if inc.Title != nil && strings.TrimSpace(*inc.Title) != "" {
		title = strings.TrimSpace(*inc.Title)
	}

	ref := ""
	if inc.Number > 0 {
		ref = fmt.Sprintf("#%d ", inc.Number)
	}

	fmt.Fprintf(&out, "# Post-mortem: %s%s\n\n", ref, title)

	if severity := IncidentSeverity(inc); severity != "" {
		fmt.Fprintf(&out, "- **Severity:** %s\n", severity)
	}

	fmt.Fprintf(&out, "- **Started:** %s\n", inc.StartedAt.UTC().Format(postmortemTimeLayout))

	if inc.ResolvedAt != nil {
		fmt.Fprintf(&out, "- **Resolved:** %s\n", inc.ResolvedAt.UTC().Format(postmortemTimeLayout))
		fmt.Fprintf(&out, "- **Duration:** %s\n", formatPostmortemDuration(inc.ResolvedAt.Sub(inc.StartedAt)))
	}

	fmt.Fprintf(&out, "- **Affected:** %s\n", affectedLine(input))

	out.WriteString("\n## Summary\n\n")

	if inc.Description != nil && strings.TrimSpace(*inc.Description) != "" {
		out.WriteString(strings.TrimSpace(*inc.Description) + "\n")
	} else {
		out.WriteString(postmortemPlaceholder + "\n")
	}

	out.WriteString("\n## Timeline\n\n")

	lines := 0

	for _, event := range input.Events {
		line := describePostmortemEvent(event, input.UserNames)
		if line == "" {
			continue
		}

		fmt.Fprintf(&out, "- **%s** — %s\n", event.CreatedAt.UTC().Format(postmortemTimeLayout), line)

		lines++
	}

	if lines == 0 {
		out.WriteString("_No events recorded._\n")
	}

	out.WriteString("\n## Root cause\n\n" + postmortemPlaceholder + "\n")
	out.WriteString("\n## Impact\n\n" + postmortemPlaceholder + "\n")
	out.WriteString("\n## Action items\n\n- [ ] " + postmortemPlaceholder + "\n")

	return out.String()
}

func affectedLine(input *PostmortemDraftInput) string {
	parts := make([]string, 0, 2)
	if input.CheckName != "" {
		parts = append(parts, "check "+input.CheckName)
	}

	if input.GroupName != "" {
		parts = append(parts, "group "+input.GroupName)
	}

	if len(parts) == 0 {
		return "no check (declared incident)"
	}

	return strings.Join(parts, ", ")
}

// formatPostmortemDuration renders "1h 30m", "45m", "30s".
func formatPostmortemDuration(elapsed time.Duration) string {
	if elapsed < 0 {
		elapsed = 0
	}

	elapsed = elapsed.Round(time.Second)
	hours := int(elapsed / time.Hour)
	minutes := int((elapsed % time.Hour) / time.Minute)
	seconds := int((elapsed % time.Minute) / time.Second)

	switch {
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	case minutes > 0:
		return fmt.Sprintf("%dm", minutes)
	default:
		return fmt.Sprintf("%ds", seconds)
	}
}

// postmortemFixedLines are the timeline lines that need nothing but the
// actor: "Acknowledged" + " by @alice" + " (via slack)".
var postmortemFixedLines = map[models.EventType]struct { //nolint:gochecknoglobals // read-only lookup table
	text    string
	withWho bool
	withVia bool
}{
	models.EventTypeIncidentAcknowledged:        {"Acknowledged", true, true},
	models.EventTypeIncidentUnacknowledged:      {"Acknowledgment withdrawn", true, false},
	models.EventTypeIncidentEscalated:           {"Escalated", false, false},
	models.EventTypeIncidentReopened:            {"Reopened: the check failed again", false, false},
	models.EventTypeIncidentSnoozed:             {"Snoozed", true, false},
	models.EventTypeIncidentUnsnoozed:           {"Snooze ended", false, false},
	models.EventTypeStatusPageIncidentPublished: {"Published to a status page", false, false},
	models.EventTypeStatusPageIncidentUpdated:   {"Status page updated", false, false},
}

// describePostmortemEvent renders one timeline line, or "" for an event the
// post-mortem leaves out (bookkeeping, earlier post-mortem edits).
func describePostmortemEvent(event *models.Event, names map[string]string) string {
	byWho := ""
	if who := postmortemActor(event, names); who != "" {
		byWho = " by " + who
	}

	if fixed, ok := postmortemFixedLines[event.EventType]; ok {
		line := fixed.text
		if fixed.withWho {
			line += byWho
		}

		if fixed.withVia {
			line += viaSuffix(event)
		}

		return line
	}

	switch event.EventType { //nolint:exhaustive // every other type is left out of the post-mortem
	case models.EventTypeIncidentCreated:
		if source, _ := event.Payload[payloadKeySource].(string); source == models.IncidentSourceDeclared {
			return "Incident declared" + byWho + viaSuffix(event)
		}

		return "Incident opened: the check started failing"
	case models.EventTypeIncidentComment:
		text, _ := event.Payload[payloadKeyCommentText].(string)

		return "Comment" + byWho + ": " + oneLine(text)
	case models.EventTypeIncidentResolved:
		return resolvedLine(event, byWho)
	default:
		return ""
	}
}

func resolvedLine(event *models.Event, byWho string) string {
	line := "Resolved" + byWho + viaSuffix(event)
	if kind, _ := event.Payload[keyResolutionType].(string); kind == models.ResolutionTypeAuto {
		line = "Resolved automatically: the check recovered"
	}

	if note, _ := event.Payload["note"].(string); strings.TrimSpace(note) != "" {
		line += ": " + oneLine(note)
	}

	return line
}

// postmortemActor names who did it: the Slack author when the action came
// from Slack, else the SolidPing user.
func postmortemActor(event *models.Event, names map[string]string) string {
	for _, key := range []string{payloadKeyAckSlackUsername, payloadKeySlackUserName, payloadKeyCommentAuthor} {
		if name, _ := event.Payload[key].(string); strings.TrimSpace(name) != "" {
			return "@" + strings.TrimPrefix(strings.TrimSpace(name), "@")
		}
	}

	if event.ActorUID != nil {
		if name := names[*event.ActorUID]; name != "" {
			return name
		}
	}

	return ""
}

func viaSuffix(event *models.Event) string {
	if via, _ := event.Payload[payloadKeyVia].(string); via != "" && via != viaWeb {
		return " (via " + via + ")"
	}

	return ""
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// DraftPostmortem drafts the post-mortem of a resolved incident from its
// timeline and saves it. When one already exists it is returned untouched
// and created is false: a draft never overwrites what someone wrote.
func (s *Service) DraftPostmortem(
	ctx context.Context, orgSlug, incidentUID, actorUID string,
) (*models.Incident, bool, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, false, ErrOrganizationNotFound
	}

	return s.draftPostmortem(ctx, org.UID, incidentUID, actorUID, viaWeb, ChatActor{})
}

// DraftPostmortemFromSlack is DraftPostmortem for `/solidping postmortem`.
func (s *Service) DraftPostmortemFromSlack(
	ctx context.Context, orgUID, incidentUID string, actor ChatActor,
) (*models.Incident, bool, error) {
	if err := s.requireChatWriter(ctx, orgUID, actor.UserUID); err != nil {
		return nil, false, err
	}

	return s.draftPostmortem(ctx, orgUID, incidentUID, actor.UserUID, CommentSourceSlack, actor)
}

func (s *Service) draftPostmortem(
	ctx context.Context, orgUID, incidentUID, actorUID, via string, actor ChatActor,
) (*models.Incident, bool, error) {
	incident, err := s.loadIncident(ctx, orgUID, incidentUID)
	if err != nil {
		return nil, false, err
	}

	if incident.Postmortem != nil && strings.TrimSpace(*incident.Postmortem) != "" {
		return incident, false, nil
	}

	if incident.State != models.IncidentStateResolved {
		return nil, false, ErrPostmortemNotResolved
	}

	input, err := s.postmortemInput(ctx, orgUID, incident)
	if err != nil {
		return nil, false, err
	}

	if err := s.savePostmortem(ctx, orgUID, incident, RenderPostmortemDraft(input),
		actorUID, via, postmortemActionDrafted, actor); err != nil {
		return nil, false, err
	}

	return incident, true, nil
}

// UpdatePostmortem saves a post-mortem edited in the dashboard.
func (s *Service) UpdatePostmortem(
	ctx context.Context, orgSlug, incidentUID, actorUID, markdown string,
) (*models.Incident, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	if len([]rune(markdown)) > MaxPostmortemLength {
		return nil, ErrPostmortemTooLong
	}

	incident, err := s.loadIncident(ctx, org.UID, incidentUID)
	if err != nil {
		return nil, err
	}

	if err := s.savePostmortem(ctx, org.UID, incident, markdown,
		actorUID, viaWeb, postmortemActionEdited, ChatActor{}); err != nil {
		return nil, err
	}

	return incident, nil
}

func (s *Service) loadIncident(ctx context.Context, orgUID, incidentUID string) (*models.Incident, error) {
	incident, err := s.db.GetIncident(ctx, orgUID, incidentUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrIncidentNotFound
		}

		return nil, fmt.Errorf("failed to get incident: %w", err)
	}

	return incident, nil
}

// postmortemInput gathers the timeline and names the draft needs.
func (s *Service) postmortemInput(
	ctx context.Context, orgUID string, incident *models.Incident,
) (*PostmortemDraftInput, error) {
	events, err := s.db.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: orgUID,
		IncidentUID:     &incident.UID,
		Ascending:       true,
		Limit:           1000,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to list incident events: %w", err)
	}

	input := &PostmortemDraftInput{Incident: incident, Events: events, UserNames: map[string]string{}}

	if check, chkErr := s.db.GetCheckIncludingDeleted(ctx, orgUID, incident.CheckUID); chkErr == nil && check != nil {
		input.CheckName = displayCheckName(check)
	}

	if incident.CheckGroupUID != nil {
		if group, grpErr := s.db.GetCheckGroup(ctx, orgUID, *incident.CheckGroupUID); grpErr == nil && group != nil {
			input.GroupName = group.Name
		}
	}

	for _, event := range events {
		if event.ActorUID == nil || input.UserNames[*event.ActorUID] != "" {
			continue
		}

		if user, usrErr := s.db.GetUser(ctx, *event.ActorUID); usrErr == nil && user != nil {
			name := strings.TrimSpace(user.Name)
			if name == "" {
				name = user.Email
			}

			input.UserNames[*event.ActorUID] = name
		}
	}

	return input, nil
}

func displayCheckName(check *models.Check) string {
	if check.Name != nil && *check.Name != "" {
		return *check.Name
	}

	if check.Slug != nil {
		return *check.Slug
	}

	return check.UID
}

// savePostmortem writes the document and its incident.postmortem_updated event.
func (s *Service) savePostmortem(
	ctx context.Context, orgUID string, incident *models.Incident, markdown, actorUID, via, action string,
	actor ChatActor,
) error {
	now := s.clock.Now()
	update := models.IncidentUpdate{Postmortem: &markdown, PostmortemUpdatedAt: &now}

	if actorUID != "" {
		update.PostmortemUpdatedBy = &actorUID
	}

	if err := s.db.UpdateIncident(ctx, incident.UID, &update); err != nil {
		return fmt.Errorf("failed to save the post-mortem: %w", err)
	}

	incident.Postmortem = &markdown
	incident.PostmortemUpdatedAt = &now
	incident.PostmortemUpdatedBy = update.PostmortemUpdatedBy

	event := models.NewEvent(orgUID, models.EventTypeIncidentPostmortemUpdated, models.ActorTypeUser)
	event.IncidentUID = &incident.UID
	event.CheckUID = incident.OptionalCheckUID()
	event.Payload = models.JSONMap{payloadKeyVia: via, payloadKeyPostmortemAction: action}

	if actorUID != "" {
		event.ActorUID = &actorUID
	}

	if actor.SlackUserID != "" {
		event.Payload[payloadKeyAckSlackUserID] = actor.SlackUserID
		event.Payload[payloadKeyAckSlackUsername] = actor.SlackUsername
	}

	if err := s.db.CreateEvent(ctx, event); err != nil {
		return fmt.Errorf("failed to record the post-mortem event: %w", err)
	}

	s.rt.PublishImmediate(ctx, orgUID, incident.CheckUID, realtime.KindIncidents, realtime.KindEvents)

	return nil
}
