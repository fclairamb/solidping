// Package knowledge serves the knowledge entries of an organization (spec
// 2026-12-11-11): the context and notes humans write about the org, a check
// group or a check, their versions, and the effective context agents read.
package knowledge

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/knowledge"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// Errors of the service, mapped to HTTP answers by the handler.
var (
	ErrOrganizationNotFound = errors.New("organization not found")
	ErrScopeNotFound        = errors.New("scope not found")
	ErrEntryNotFound        = errors.New("knowledge entry not found")
	ErrIncidentNotFound     = errors.New("incident not found")
	ErrContextExists        = errors.New("this scope already has a context")
	ErrTooManyNotes         = errors.New("this scope holds the maximum number of notes")
	ErrVersionNotFound      = errors.New("version not found")
	ErrConflict             = errors.New("the entry was changed meanwhile, reload it")
	ErrOrgAdminRequired     = errors.New("only an admin edits the organization's knowledge")
	ErrForbidden            = teamaccess.ErrForbidden
	// ErrAgentForbidden refuses an AI agent anything but writing notes and
	// editing or archiving its own (spec 2026-12-11-12).
	ErrAgentForbidden = errors.New("an AI agent may only write notes, and edit or archive the notes it wrote")
	// ErrAgentRateLimited refuses an agent note over the daily limit of a scope.
	ErrAgentRateLimited = fmt.Errorf("AI agents wrote %d notes on this scope in the last 24 hours, the limit",
		knowledge.MaxAgentNotesPerScopePerDay)
	// ErrTooManyUnvalidated refuses an agent note while too many wait for a human.
	ErrTooManyUnvalidated = fmt.Errorf("%d notes of AI agents wait for a human on this scope: "+
		"validate or archive some first", knowledge.MaxUnvalidatedAgentNotesPerScope)
	// ErrNotAgentNote refuses to validate an entry no agent wrote.
	ErrNotAgentNote = errors.New("only a note an AI agent wrote is validated")
)

// kindMessage is the validation message of an unknown kind.
const kindMessage = "must be context, note or runbook"

// Service is the knowledge entries service.
type Service struct {
	db db.Service
}

// NewService builds the service.
func NewService(dbService db.Service) *Service {
	return &Service{db: dbService}
}

// EntryResponse is one entry as the API returns it.
type EntryResponse struct {
	UID         string                   `json:"uid"`
	ScopeType   string                   `json:"scopeType"`
	ScopeUID    string                   `json:"scopeUid,omitempty"`
	Kind        string                   `json:"kind"`
	Title       *string                  `json:"title,omitempty"`
	Body        string                   `json:"body"`
	Fields      map[string]any           `json:"fields,omitempty"`
	Trigger     *models.KnowledgeTrigger `json:"trigger,omitempty"`
	Status      string                   `json:"status"`
	AuthorType  string                   `json:"authorType"`
	AuthorUID   *string                  `json:"authorUid,omitempty"`
	AuthorName  string                   `json:"authorName,omitempty"`
	ValidatedAt *time.Time               `json:"validatedAt,omitempty"`
	ValidatedBy *string                  `json:"validatedBy,omitempty"`
	// Unverified is set on a note an AI agent wrote that no human validated.
	Unverified bool      `json:"unverified"`
	Version    int       `json:"version"`
	CanEdit    bool      `json:"canEdit"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

// ListResponse is the answer of the list endpoint. CanEdit and ReadOnlyReason
// describe the scope when the request named one.
type ListResponse struct {
	Data           []*EntryResponse `json:"data"`
	CanEdit        *bool            `json:"canEdit,omitempty"`
	ReadOnlyReason string           `json:"readOnlyReason,omitempty"`
}

// VersionResponse is one version of an entry, the current one included.
type VersionResponse struct {
	Version    int            `json:"version"`
	Current    bool           `json:"current"`
	Title      *string        `json:"title,omitempty"`
	Body       string         `json:"body"`
	Fields     map[string]any `json:"fields,omitempty"`
	AuthorType string         `json:"authorType"`
	AuthorUID  *string        `json:"authorUid,omitempty"`
	AuthorName string         `json:"authorName,omitempty"`
	CreatedAt  time.Time      `json:"createdAt"`
}

// ListRequest filters the list. Empty values are not filtered on; ScopeType
// "org" selects the organization's own entries.
type ListRequest struct {
	ScopeType string
	ScopeUID  string
	Kind      string
	Status    string
	// Unvalidated keeps the active notes of AI agents no human validated.
	Unvalidated bool
	// IncidentUID keeps the notes AI agents wrote on the incident's check,
	// its groups and the org while the incident was open.
	IncidentUID string
}

// CreateRequest is the body of POST /knowledge.
type CreateRequest struct {
	ScopeType string                   `json:"scopeType"`
	ScopeUID  string                   `json:"scopeUid"`
	Kind      string                   `json:"kind"`
	Title     *string                  `json:"title"`
	Body      string                   `json:"body"`
	Fields    map[string]any           `json:"fields"`
	Trigger   *models.KnowledgeTrigger `json:"trigger"`
}

// UpdateRequest is the body of PATCH /knowledge/:uid. Absent fields stay.
// Fields replaces the whole set when present.
type UpdateRequest struct {
	Title  *string         `json:"title"`
	Body   *string         `json:"body"`
	Fields *map[string]any `json:"fields"`
	// Trigger replaces the trigger of a runbook when present.
	Trigger *models.KnowledgeTrigger `json:"trigger"`
	Status  *string                  `json:"status"`
}

// scope is a resolved scope of the organization.
type scope struct {
	kind     string
	uid      string
	groupUID *string // group the scope sits in: the group itself, or the check's group
	filter   models.KnowledgeScopeFilter
}

func (s *Service) org(ctx context.Context, orgSlug string) (*models.Organization, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, fmt.Errorf("get organization: %w", err)
	}

	return org, nil
}

// resolveScope reads the scope a request names. A group or check is named by
// its uid or slug.
func (s *Service) resolveScope(ctx context.Context, orgUID, scopeType, scopeUID string) (*scope, error) {
	switch scopeType {
	case knowledge.ScopeOrg:
		return &scope{kind: knowledge.ScopeOrg}, nil
	case knowledge.ScopeGroup:
		if scopeUID == "" {
			return nil, ErrScopeNotFound
		}

		group, err := s.db.GetCheckGroupByUidOrSlug(ctx, orgUID, scopeUID)
		if err != nil || group == nil {
			return nil, ErrScopeNotFound
		}

		uid := group.UID

		return &scope{
			kind: knowledge.ScopeGroup, uid: uid, groupUID: &uid,
			filter: models.KnowledgeScopeFilter{CheckGroupUID: &uid},
		}, nil
	case knowledge.ScopeCheck:
		if scopeUID == "" {
			return nil, ErrScopeNotFound
		}

		check, err := s.db.GetCheckByUidOrSlug(ctx, orgUID, scopeUID)
		if err != nil || check == nil {
			return nil, ErrScopeNotFound
		}

		uid := check.UID

		return &scope{
			kind: knowledge.ScopeCheck, uid: uid, groupUID: check.CheckGroupUID,
			filter: models.KnowledgeScopeFilter{CheckUID: &uid},
		}, nil
	default:
		return nil, &knowledge.ValidationError{Field: "scopeType", Message: "must be org, group or check"}
	}
}

func (s *Service) scopeOfEntry(ctx context.Context, entry *models.KnowledgeEntry) (*scope, error) {
	scopeType, scopeUID := knowledge.ScopeOf(entry)

	return s.resolveScope(ctx, entry.OrganizationUID, scopeType, scopeUID)
}

// fieldKind names the kind field in validation errors.
const fieldKind = "kind"

// editDenial is why the caller cannot write the scope, nil when they can.
// An AI agent never edits a scope as a person does: its notes follow
// agentDenial.
func editDenial(ctx context.Context, target *scope) error {
	if knowledge.AgentFromContext(ctx) != "" {
		return ErrAgentForbidden
	}

	switch target.kind {
	case knowledge.ScopeOrg:
		if !knowledge.IsOrgEditor(ctx) {
			return ErrOrgAdminRequired
		}
	case knowledge.ScopeGroup:
		if !teamaccess.FromContext(ctx).CanEditGroup(target.uid) {
			return ErrForbidden
		}
	default:
		if !teamaccess.FromContext(ctx).CanEditIn(target.groupUID) {
			return ErrForbidden
		}
	}

	return nil
}

// List lists the entries of the organization.
func (s *Service) List(ctx context.Context, orgSlug string, req *ListRequest) (*ListResponse, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	filter := &models.KnowledgeFilter{OrganizationUID: org.UID}
	resp := &ListResponse{}

	if req.ScopeType != "" {
		target, errScope := s.resolveScope(ctx, org.UID, req.ScopeType, req.ScopeUID)
		if errScope != nil {
			return nil, errScope
		}

		filter.Scopes = []models.KnowledgeScopeFilter{target.filter}

		denial := editDenial(ctx, target)
		canEdit := denial == nil
		resp.CanEdit = &canEdit

		if denial != nil {
			resp.ReadOnlyReason = denial.Error()
		}
	}

	window, err := s.narrowList(ctx, org.UID, req, filter)
	if err != nil {
		return nil, err
	}

	entries, err := s.db.ListKnowledgeEntries(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list knowledge: %w", err)
	}

	resp.Data = make([]*EntryResponse, 0, len(entries))
	cache := newRenderCache()

	for _, entry := range entries {
		if req.Unvalidated && !entry.IsUnverifiedAgentNote() {
			continue
		}

		if window != nil && !window.holds(entry) {
			continue
		}

		resp.Data = append(resp.Data, s.toResponse(ctx, entry, cache))
	}

	return resp, nil
}

// narrowList applies the kind, status, review and incident filters of a list
// request. It returns the incident window when the request names one.
func (s *Service) narrowList(
	ctx context.Context, orgUID string, req *ListRequest, filter *models.KnowledgeFilter,
) (*incidentWindow, error) {
	if req.Kind != "" {
		if !models.KnowledgeKind(req.Kind).IsValid() {
			return nil, &knowledge.ValidationError{Field: fieldKind, Message: kindMessage}
		}

		filter.Kind = models.KnowledgeKind(req.Kind)
	}

	if req.Unvalidated || req.IncidentUID != "" {
		filter.Kind = models.KnowledgeKindNote
		filter.Status = models.KnowledgeStatusActive
	}

	var window *incidentWindow

	if req.IncidentUID != "" {
		found, err := s.incidentWindow(ctx, orgUID, req.IncidentUID)
		if err != nil {
			return nil, err
		}

		window = found
		filter.Scopes = found.scopes
	}

	if req.Status != "" {
		if !models.KnowledgeStatus(req.Status).IsValid() {
			return nil, &knowledge.ValidationError{Field: "status", Message: "must be active or archived"}
		}

		filter.Status = models.KnowledgeStatus(req.Status)
	}

	return window, nil
}

// incidentWindow is the scopes of an incident's check chain and the time it
// was open.
type incidentWindow struct {
	scopes []models.KnowledgeScopeFilter
	from   time.Time
	until  *time.Time
}

func (w *incidentWindow) holds(entry *models.KnowledgeEntry) bool {
	if entry.AuthorType != models.KnowledgeAuthorAgent || entry.CreatedAt.Before(w.from) {
		return false
	}

	return w.until == nil || !entry.CreatedAt.After(*w.until)
}

func (s *Service) incidentWindow(ctx context.Context, orgUID, incidentUID string) (*incidentWindow, error) {
	incident, err := s.db.GetIncident(ctx, orgUID, incidentUID)
	if err != nil || incident == nil {
		return nil, ErrIncidentNotFound
	}

	window := &incidentWindow{
		scopes: []models.KnowledgeScopeFilter{{}},
		from:   incident.StartedAt,
		until:  incident.ResolvedAt,
	}

	if incident.CheckUID == "" {
		return window, nil
	}

	check, err := s.db.GetCheck(ctx, orgUID, incident.CheckUID)
	if err != nil || check == nil {
		return window, nil //nolint:nilerr // A deleted check leaves the org's notes.
	}

	uid := check.UID
	window.scopes = append(window.scopes, models.KnowledgeScopeFilter{CheckUID: &uid})

	if check.CheckGroupUID != nil {
		groups, errGroups := s.db.ListCheckGroups(ctx, orgUID)
		if errGroups != nil {
			return nil, fmt.Errorf("list check groups: %w", errGroups)
		}

		for _, group := range models.NewCheckGroupTree(groups).Ancestors(*check.CheckGroupUID) {
			groupUID := group.UID
			window.scopes = append(window.scopes, models.KnowledgeScopeFilter{CheckGroupUID: &groupUID})
		}
	}

	return window, nil
}

// Get returns one entry.
func (s *Service) Get(ctx context.Context, orgSlug, uid string) (*EntryResponse, error) {
	entry, err := s.load(ctx, orgSlug, uid)
	if err != nil {
		return nil, err
	}

	return s.toResponse(ctx, entry, newRenderCache()), nil
}

func (s *Service) load(ctx context.Context, orgSlug, uid string) (*models.KnowledgeEntry, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	entry, err := s.db.GetKnowledgeEntry(ctx, org.UID, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrEntryNotFound
		}

		return nil, fmt.Errorf("get knowledge entry: %w", err)
	}

	return entry, nil
}

// Create writes a new context or note.
func (s *Service) Create(ctx context.Context, orgSlug string, req *CreateRequest) (*EntryResponse, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	kind := models.KnowledgeKind(req.Kind)
	if !kind.IsValid() {
		return nil, &knowledge.ValidationError{Field: fieldKind, Message: kindMessage}
	}

	target, err := s.resolveScope(ctx, org.UID, req.ScopeType, req.ScopeUID)
	if err != nil {
		return nil, err
	}

	agent := knowledge.AgentFromContext(ctx) != ""

	entry, err := newEntry(ctx, org.UID, kind, target, req, agent)
	if err != nil {
		return nil, err
	}

	if agent {
		existing, errAgent := s.checkAgentRoom(ctx, org.UID, target, entry.Body)
		if errAgent != nil || existing != nil {
			if existing != nil {
				return s.toResponse(ctx, existing, newRenderCache()), nil
			}

			return nil, errAgent
		}
	}

	if err := s.checkRoom(ctx, org.UID, target, kind); err != nil {
		return nil, err
	}

	if err := s.db.CreateKnowledgeEntry(ctx, entry); err != nil {
		if isUniqueViolation(err) {
			return nil, ErrContextExists
		}

		return nil, fmt.Errorf("create knowledge entry: %w", err)
	}

	s.record(ctx, models.EventTypeKnowledgeCreated, entry)

	return s.toResponse(ctx, entry, newRenderCache()), nil
}

// newEntry checks that the caller may write the entry on its scope, then
// builds it from the request. An agent writes notes only.
func newEntry(
	ctx context.Context, orgUID string, kind models.KnowledgeKind, target *scope, req *CreateRequest, agent bool,
) (*models.KnowledgeEntry, error) {
	switch {
	case agent && kind != models.KnowledgeKindNote:
		return nil, ErrAgentForbidden
	case !agent:
		if err := editDenial(ctx, target); err != nil {
			return nil, err
		}
	}

	entry := models.NewKnowledgeEntry(orgUID, kind)
	entry.CheckGroupUID = target.filter.CheckGroupUID
	entry.CheckUID = target.filter.CheckUID
	entry.AuthorUID = actorUID(ctx)

	if agent {
		entry.AuthorType = models.KnowledgeAuthorAgent
	}

	if err := applyContent(entry, normalizeTitle(req.Title), req.Body, req.Fields); err != nil {
		return nil, err
	}

	trigger, err := knowledge.NormalizeTrigger(kind, req.Trigger)
	if err != nil {
		return nil, err
	}

	entry.Trigger = trigger

	return entry, nil
}

// checkRoom refuses a second context, or a note over the per-scope limit.
func (s *Service) checkRoom(ctx context.Context, orgUID string, target *scope, kind models.KnowledgeKind) error {
	existing, err := s.db.ListKnowledgeEntries(ctx, &models.KnowledgeFilter{
		OrganizationUID: orgUID, Scopes: []models.KnowledgeScopeFilter{target.filter}, Kind: kind,
	})
	if err != nil {
		return fmt.Errorf("count knowledge: %w", err)
	}

	if kind == models.KnowledgeKindContext && len(existing) > 0 {
		return ErrContextExists
	}

	if kind == models.KnowledgeKindNote && len(existing) >= knowledge.MaxNotesPerScope {
		return ErrTooManyNotes
	}

	return nil
}

// checkAgentRoom returns the note an agent already wrote with this body on the
// scope, or refuses a new one over the daily or unvalidated limits.
func (s *Service) checkAgentRoom(
	ctx context.Context, orgUID string, target *scope, body string,
) (*models.KnowledgeEntry, error) {
	notes, err := s.db.ListKnowledgeEntries(ctx, &models.KnowledgeFilter{
		OrganizationUID: orgUID, Scopes: []models.KnowledgeScopeFilter{target.filter}, Kind: models.KnowledgeKindNote,
	})
	if err != nil {
		return nil, fmt.Errorf("count knowledge: %w", err)
	}

	dayAgo := time.Now().Add(-24 * time.Hour)
	today, unvalidated := 0, 0

	for _, note := range notes {
		if note.Status == models.KnowledgeStatusActive && strings.TrimSpace(note.Body) == strings.TrimSpace(body) {
			return note, nil
		}

		if note.AuthorType != models.KnowledgeAuthorAgent {
			continue
		}

		if note.CreatedAt.After(dayAgo) {
			today++
		}

		if note.Status == models.KnowledgeStatusActive && note.ValidatedAt == nil {
			unvalidated++
		}
	}

	switch {
	case today >= knowledge.MaxAgentNotesPerScopePerDay:
		return nil, ErrAgentRateLimited
	case unvalidated >= knowledge.MaxUnvalidatedAgentNotesPerScope:
		return nil, ErrTooManyUnvalidated
	default:
		return nil, nil //nolint:nilnil // Room, and no note to return.
	}
}

// agentDenial is why the AI agent calling cannot change an entry, nil when it
// wrote that note itself.
func agentDenial(ctx context.Context, entry *models.KnowledgeEntry) error {
	author := actorUID(ctx)
	if entry.Kind != models.KnowledgeKindNote || entry.AuthorType != models.KnowledgeAuthorAgent ||
		author == nil || entry.AuthorUID == nil || *entry.AuthorUID != *author {
		return ErrAgentForbidden
	}

	return nil
}

func normalizeTitle(title *string) *string {
	if title == nil {
		return nil
	}

	trimmed := strings.TrimSpace(*title)
	if trimmed == "" {
		return nil
	}

	return &trimmed
}

// applyContent validates and sets the title, body and fields of an entry.
func applyContent(entry *models.KnowledgeEntry, title *string, body string, fields map[string]any) error {
	if err := knowledge.ValidateTitle(entry.Kind, title); err != nil {
		return err
	}

	if err := knowledge.ValidateBody(entry.Kind, body); err != nil {
		return err
	}

	normalized, err := knowledge.NormalizeFields(entry.Kind, fields)
	if err != nil {
		return err
	}

	entry.Title = title
	entry.Body = body
	entry.Fields = normalized

	return nil
}

// Update changes an entry. A change of the title, body or fields is a new
// version; a status change alone is not.
func (s *Service) Update(ctx context.Context, orgSlug, uid string, req *UpdateRequest) (*EntryResponse, error) {
	prev, err := s.load(ctx, orgSlug, uid)
	if err != nil {
		return nil, err
	}

	agent := knowledge.AgentFromContext(ctx) != ""
	if agent {
		if errAgent := agentDenial(ctx, prev); errAgent != nil {
			return nil, errAgent
		}
	} else if errAuth := s.authorizeEntry(ctx, prev); errAuth != nil {
		return nil, errAuth
	}

	next := *prev

	eventType, err := applyUpdate(prev, &next, req)
	if err != nil {
		return nil, err
	}

	contentChanged := contentDiffers(prev, &next)
	if !contentChanged && next.Status == prev.Status {
		return s.toResponse(ctx, prev, newRenderCache()), nil
	}

	if contentChanged {
		stampEdit(ctx, prev, &next, agent)
	}

	next.UpdatedAt = time.Now()

	if err := s.save(ctx, prev, &next); err != nil {
		return nil, err
	}

	s.record(ctx, eventType, &next)

	return s.toResponse(ctx, &next, newRenderCache()), nil
}

// applyUpdate copies the request's changes onto next and returns the event
// the change records: archived when the entry is archived, updated otherwise.
func applyUpdate(prev, next *models.KnowledgeEntry, req *UpdateRequest) (models.EventType, error) {
	title, body, fields := prev.Title, prev.Body, map[string]any(prev.Fields)
	if req.Title != nil {
		title = normalizeTitle(req.Title)
	}

	if req.Body != nil {
		body = *req.Body
	}

	if req.Fields != nil {
		fields = *req.Fields
	}

	if err := applyContent(next, title, body, fields); err != nil {
		return "", err
	}

	if req.Trigger != nil {
		trigger, err := knowledge.NormalizeTrigger(next.Kind, req.Trigger)
		if err != nil {
			return "", err
		}

		next.Trigger = trigger
	}

	eventType := models.EventTypeKnowledgeUpdated

	if req.Status != nil {
		status := models.KnowledgeStatus(*req.Status)
		if !status.IsValid() {
			return "", &knowledge.ValidationError{Field: "status", Message: "must be active or archived"}
		}

		if status != prev.Status && status == models.KnowledgeStatusArchived {
			eventType = models.EventTypeKnowledgeArchived
		}

		next.Status = status
	}

	return eventType, nil
}

// stampEdit records who changed the content. An agent's edit is its own note
// again, to be validated anew; a person who edits an agent's note has read
// it, so the note is validated.
func stampEdit(ctx context.Context, prev, next *models.KnowledgeEntry, agent bool) {
	next.Version = prev.Version + 1
	next.AuthorType = models.KnowledgeAuthorUser
	next.AuthorUID = actorUID(ctx)

	switch {
	case agent:
		next.AuthorType = models.KnowledgeAuthorAgent
		next.ValidatedAt, next.ValidatedBy = nil, nil
	case prev.IsUnverifiedAgentNote():
		now := time.Now()
		next.ValidatedAt, next.ValidatedBy = &now, actorUID(ctx)
	}
}

func (s *Service) save(ctx context.Context, prev, next *models.KnowledgeEntry) error {
	if err := s.db.UpdateKnowledgeEntry(ctx, prev, next); err != nil {
		if errors.Is(err, db.ErrKnowledgeVersionConflict) {
			return ErrConflict
		}

		return fmt.Errorf("update knowledge entry: %w", err)
	}

	return nil
}

func contentDiffers(prev, next *models.KnowledgeEntry) bool {
	if prev.Body != next.Body || ptrString(prev.Title) != ptrString(next.Title) {
		return true
	}

	if !reflect.DeepEqual(prev.Trigger, next.Trigger) {
		return true
	}

	if len(prev.Fields) != len(next.Fields) {
		return true
	}

	for key, value := range prev.Fields {
		if next.Fields[key] != value {
			return true
		}
	}

	return false
}

func ptrString(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func (s *Service) authorizeEntry(ctx context.Context, entry *models.KnowledgeEntry) error {
	target, err := s.scopeOfEntry(ctx, entry)
	if err != nil {
		return err
	}

	return editDenial(ctx, target)
}

// Delete soft-deletes an entry.
func (s *Service) Delete(ctx context.Context, orgSlug, uid string) error {
	entry, err := s.load(ctx, orgSlug, uid)
	if err != nil {
		return err
	}

	if err := s.authorizeEntry(ctx, entry); err != nil {
		return err
	}

	if err := s.db.DeleteKnowledgeEntry(ctx, entry.UID); err != nil {
		return fmt.Errorf("delete knowledge entry: %w", err)
	}

	s.record(ctx, models.EventTypeKnowledgeDeleted, entry)

	return nil
}

// Validate marks a note an AI agent wrote as read by a person who can edit
// its scope (spec 2026-12-11-12).
func (s *Service) Validate(ctx context.Context, orgSlug, uid string) (*EntryResponse, error) {
	prev, err := s.load(ctx, orgSlug, uid)
	if err != nil {
		return nil, err
	}

	if errAuth := s.authorizeEntry(ctx, prev); errAuth != nil {
		return nil, errAuth
	}

	if prev.AuthorType != models.KnowledgeAuthorAgent {
		return nil, ErrNotAgentNote
	}

	if prev.ValidatedAt != nil {
		return s.toResponse(ctx, prev, newRenderCache()), nil
	}

	next := *prev
	now := time.Now()
	next.ValidatedAt, next.ValidatedBy = &now, actorUID(ctx)
	next.UpdatedAt = now

	if err := s.save(ctx, prev, &next); err != nil {
		return nil, err
	}

	s.record(ctx, models.EventTypeKnowledgeValidated, &next)

	return s.toResponse(ctx, &next, newRenderCache()), nil
}

// TriggerMatchRequest asks which checks of a scope a runbook trigger matches.
type TriggerMatchRequest struct {
	ScopeType string                   `json:"scopeType"`
	ScopeUID  string                   `json:"scopeUid"`
	Trigger   *models.KnowledgeTrigger `json:"trigger"`
}

// TriggerMatchCheck is one check a trigger matches.
type TriggerMatchCheck struct {
	UID  string `json:"uid"`
	Name string `json:"name"`
	Slug string `json:"slug,omitempty"`
	Type string `json:"type"`
}

// TriggerMatchResponse lists the checks of the scope whose type and labels
// match; the failure reason and the event are matched at incident time.
type TriggerMatchResponse struct {
	Data  []TriggerMatchCheck `json:"data"`
	Total int                 `json:"total"`
}

// TriggerMatches lists the checks of a scope a runbook trigger matches today.
func (s *Service) TriggerMatches(
	ctx context.Context, orgSlug string, req *TriggerMatchRequest,
) (*TriggerMatchResponse, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	target, err := s.resolveScope(ctx, org.UID, req.ScopeType, req.ScopeUID)
	if err != nil {
		return nil, err
	}

	trigger, err := knowledge.NormalizeTrigger(models.KnowledgeKindRunbook, req.Trigger)
	if err != nil {
		return nil, err
	}

	checks, err := s.checksOfScope(ctx, org.UID, target)
	if err != nil {
		return nil, err
	}

	uids := make([]string, 0, len(checks))
	for _, check := range checks {
		uids = append(uids, check.UID)
	}

	labels, err := s.db.GetLabelsForChecks(ctx, uids)
	if err != nil {
		return nil, fmt.Errorf("get labels: %w", err)
	}

	resp := &TriggerMatchResponse{Data: []TriggerMatchCheck{}, Total: len(checks)}

	for _, check := range checks {
		if !knowledge.TriggerMatchesCheck(trigger, check.Type, knowledge.LabelStrings(labels[check.UID])) {
			continue
		}

		match := TriggerMatchCheck{UID: check.UID, Type: check.Type, Name: ptrString(check.Name)}
		match.Slug = ptrString(check.Slug)

		if match.Name == "" {
			match.Name = match.Slug
		}

		resp.Data = append(resp.Data, match)
	}

	return resp, nil
}

// checksOfScope lists the checks a scope covers: every check of the org, the
// checks of a group and its sub-groups, or the check itself.
func (s *Service) checksOfScope(ctx context.Context, orgUID string, target *scope) ([]*models.Check, error) {
	if target.kind == knowledge.ScopeCheck {
		check, err := s.db.GetCheck(ctx, orgUID, target.uid)
		if err != nil {
			return nil, fmt.Errorf("get check: %w", err)
		}

		return []*models.Check{check}, nil
	}

	checks, _, err := s.db.ListChecks(ctx, orgUID, &models.ListChecksFilter{})
	if err != nil {
		return nil, fmt.Errorf("list checks: %w", err)
	}

	if target.kind == knowledge.ScopeOrg {
		return checks, nil
	}

	groups, err := s.db.ListCheckGroups(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("list check groups: %w", err)
	}

	tree := models.NewCheckGroupTree(groups)
	out := make([]*models.Check, 0, len(checks))

	for _, check := range checks {
		if check.CheckGroupUID != nil && tree.IsInSubtree(target.uid, *check.CheckGroupUID) {
			out = append(out, check)
		}
	}

	return out, nil
}

// Versions lists the versions of an entry, the current one first.
func (s *Service) Versions(ctx context.Context, orgSlug, uid string) ([]*VersionResponse, error) {
	entry, err := s.load(ctx, orgSlug, uid)
	if err != nil {
		return nil, err
	}

	rows, err := s.db.ListKnowledgeEntryVersions(ctx, entry.UID)
	if err != nil {
		return nil, fmt.Errorf("list versions: %w", err)
	}

	cache := newRenderCache()
	out := make([]*VersionResponse, 0, len(rows)+1)
	out = append(out, &VersionResponse{
		Version: entry.Version, Current: true, Title: entry.Title, Body: entry.Body, Fields: entry.Fields,
		AuthorType: string(entry.AuthorType), AuthorUID: entry.AuthorUID,
		AuthorName: s.userName(ctx, entry.AuthorUID, cache), CreatedAt: entry.UpdatedAt,
	})

	for _, row := range rows {
		out = append(out, &VersionResponse{
			Version: row.Version, Title: row.Title, Body: row.Body, Fields: row.Fields,
			AuthorType: string(row.AuthorType), AuthorUID: row.AuthorUID,
			AuthorName: s.userName(ctx, row.AuthorUID, cache), CreatedAt: row.CreatedAt,
		})
	}

	return out, nil
}

// Revert writes an earlier version again, as a new version.
func (s *Service) Revert(ctx context.Context, orgSlug, uid string, version int) (*EntryResponse, error) {
	prev, err := s.load(ctx, orgSlug, uid)
	if err != nil {
		return nil, err
	}

	if errAuth := s.authorizeEntry(ctx, prev); errAuth != nil {
		return nil, errAuth
	}

	if version == prev.Version {
		return nil, &knowledge.ValidationError{Field: "version", Message: "is the current version"}
	}

	row, err := s.db.GetKnowledgeEntryVersion(ctx, prev.UID, version)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrVersionNotFound
		}

		return nil, fmt.Errorf("get version: %w", err)
	}

	next := *prev
	if err := applyContent(&next, row.Title, row.Body, row.Fields); err != nil {
		return nil, err
	}

	next.Version = prev.Version + 1
	next.AuthorType = models.KnowledgeAuthorUser
	next.AuthorUID = actorUID(ctx)
	next.UpdatedAt = time.Now()

	if err := s.save(ctx, prev, &next); err != nil {
		return nil, err
	}

	s.record(ctx, models.EventTypeKnowledgeReverted, &next)

	return s.toResponse(ctx, &next, newRenderCache()), nil
}

// CheckContext is the effective context of a check.
func (s *Service) CheckContext(ctx context.Context, orgSlug, checkIdentifier string) (*knowledge.Assembled, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	check, err := s.db.GetCheckByUidOrSlug(ctx, org.UID, checkIdentifier)
	if err != nil || check == nil {
		return nil, ErrScopeNotFound
	}

	return knowledge.Assemble(ctx, s.db, org.UID, check.UID, "")
}

// IncidentContext is the effective context of an incident's check.
func (s *Service) IncidentContext(ctx context.Context, orgSlug, incidentUID string) (*knowledge.Assembled, error) {
	org, err := s.org(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	incident, err := s.db.GetIncident(ctx, org.UID, incidentUID)
	if err != nil || incident == nil {
		return nil, ErrIncidentNotFound
	}

	return knowledge.Assemble(ctx, s.db, org.UID, incident.CheckUID, incident.UID)
}

func actorUID(ctx context.Context) *string {
	if uid := audit.ActorFromContext(ctx).UserUID; uid != "" {
		return &uid
	}

	return nil
}

func (s *Service) record(ctx context.Context, eventType models.EventType, entry *models.KnowledgeEntry) {
	scopeType, scopeUID := knowledge.ScopeOf(entry)

	audit.Record(ctx, s.db, entry.OrganizationUID, eventType,
		audit.Target{Type: "knowledge", UID: entry.UID},
		models.JSONMap{
			"entryUid":  entry.UID,
			"scopeType": scopeType,
			"scopeUid":  scopeUID,
			"kind":      string(entry.Kind),
			"version":   entry.Version,
		})
}

// renderCache spares the lookups shared by the entries of one answer.
type renderCache struct {
	names   map[string]string
	canEdit map[string]bool
}

func newRenderCache() *renderCache {
	return &renderCache{names: map[string]string{}, canEdit: map[string]bool{}}
}

func (s *Service) userName(ctx context.Context, uid *string, cache *renderCache) string {
	if uid == nil {
		return ""
	}

	if name, ok := cache.names[*uid]; ok {
		return name
	}

	name := ""
	if user, err := s.db.GetUser(ctx, *uid); err == nil && user != nil {
		name = user.Name
		if name == "" {
			name = user.Email
		}
	}

	cache.names[*uid] = name

	return name
}

func (s *Service) toResponse(
	ctx context.Context, entry *models.KnowledgeEntry, cache *renderCache,
) *EntryResponse {
	scopeType, scopeUID := knowledge.ScopeOf(entry)

	canEdit, known := cache.canEdit[scopeType+":"+scopeUID]
	if !known {
		if target, err := s.scopeOfEntry(ctx, entry); err == nil {
			canEdit = editDenial(ctx, target) == nil
		}

		cache.canEdit[scopeType+":"+scopeUID] = canEdit
	}

	return &EntryResponse{
		UID:         entry.UID,
		ScopeType:   scopeType,
		ScopeUID:    scopeUID,
		Kind:        string(entry.Kind),
		Title:       entry.Title,
		Body:        entry.Body,
		Fields:      entry.Fields,
		Trigger:     entry.Trigger,
		Status:      string(entry.Status),
		AuthorType:  string(entry.AuthorType),
		AuthorUID:   entry.AuthorUID,
		AuthorName:  s.userName(ctx, entry.AuthorUID, cache),
		ValidatedAt: entry.ValidatedAt,
		ValidatedBy: entry.ValidatedBy,
		Unverified:  entry.IsUnverifiedAgentNote(),
		Version:     entry.Version,
		CanEdit:     canEdit,
		CreatedAt:   entry.CreatedAt,
		UpdatedAt:   entry.UpdatedAt,
	}
}

// isUniqueViolation recognizes the unique index refusing a second live
// context, on both engines.
func isUniqueViolation(err error) bool {
	msg := strings.ToLower(err.Error())

	return strings.Contains(msg, "unique") || strings.Contains(msg, "duplicate key")
}
