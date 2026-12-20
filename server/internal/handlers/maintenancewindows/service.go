// Package maintenancewindows provides HTTP handlers for maintenance window management endpoints.
package maintenancewindows

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/statuspageassets"
	"github.com/fclairamb/solidping/server/internal/handlers/statusupdates"
)

// Service errors.
var (
	// ErrOrganizationNotFound is returned when an organization is not found.
	ErrOrganizationNotFound = errors.New("organization not found")
	// ErrMaintenanceWindowNotFound is returned when a maintenance window is not found.
	ErrMaintenanceWindowNotFound = errors.New("maintenance window not found")
	// ErrTitleRequired is returned when the title is missing.
	ErrTitleRequired = errors.New("title is required")
	// ErrInvalidTimeRange is returned when end_at is not after start_at.
	ErrInvalidTimeRange = errors.New("end must be after start")
	// ErrInvalidRecurrence is returned when the recurrence value is not valid.
	ErrInvalidRecurrence = errors.New("recurrence must be none, daily, weekly, or monthly")
)

// isValidRecurrence checks if a recurrence value is valid.
func isValidRecurrence(recurrence string) bool {
	switch recurrence {
	case models.RecurrenceNone, models.RecurrenceDaily, models.RecurrenceWeekly, models.RecurrenceMonthly:
		return true
	default:
		return false
	}
}

// Service provides business logic for maintenance window management.
type Service struct {
	db db.Service
	// pageMemo evicts the org's memoized public status pages after a window
	// write (spec 2026-11-27-06). Optional; nil means no memo.
	pageMemo PageMemoInvalidator
	// maintenanceCache drops the in-process maintenance-window caches after a
	// window write (issue #1615), so the result-ingest paths re-resolve
	// windows on their next probe instead of up to maintenance.CacheTTL
	// later. Optional; nil means no invalidation (tests).
	maintenanceCache MaintenanceCacheInvalidator
	// notifier mails the subscribers of the pages a window is published on,
	// once (spec 2026-12-01-03). Optional; nil means no subscriber mail.
	notifier statusupdates.SubscriberNotifier
	// notifyWG tracks in-flight notification goroutines (tests wait on it).
	notifyWG sync.WaitGroup
}

// PageMemoInvalidator evicts memoized public status-page views. Injected to
// avoid an import cycle with the statuspages package.
type PageMemoInvalidator interface {
	// InvalidateOrg drops every memoized view in an organization.
	InvalidateOrg(orgUID string)
}

// MaintenanceCacheInvalidator drops the process's cached maintenance-window
// definitions. Injected (as the shared *maintenance.Resolver) to avoid an
// import cycle with the incidents package.
type MaintenanceCacheInvalidator interface {
	// InvalidateAll drops every cached window definition.
	InvalidateAll()
}

// SetPageMemoInvalidator wires the status-page view memo. Optional.
func (s *Service) SetPageMemoInvalidator(inv PageMemoInvalidator) {
	s.pageMemo = inv
}

// SetMaintenanceCacheInvalidator wires the shared maintenance resolver
// (issue #1615). Optional.
func (s *Service) SetMaintenanceCacheInvalidator(inv MaintenanceCacheInvalidator) {
	s.maintenanceCache = inv
}

// SetSubscriberNotifier wires the subscriber fan-out. Optional.
func (s *Service) SetSubscriberNotifier(notifier statusupdates.SubscriberNotifier) {
	s.notifier = notifier
}

func (s *Service) invalidatePages(orgUID string) {
	if s.pageMemo != nil {
		s.pageMemo.InvalidateOrg(orgUID)
	}
}

func (s *Service) invalidateMaintenanceCache() {
	if s.maintenanceCache != nil {
		s.maintenanceCache.InvalidateAll()
	}
}

// NewService creates a new maintenance windows service.
func NewService(dbService db.Service) *Service {
	return &Service{db: dbService}
}

// MaintenanceWindowResponse represents a maintenance window in API responses.
type MaintenanceWindowResponse struct {
	UID string `json:"uid"`
	// Slug is the optional per-org-unique manifest key set by `sp apply`;
	// ManagedBy names the manifest that owns the row.
	Slug          *string    `json:"slug,omitempty"`
	ManagedBy     *string    `json:"managedBy,omitempty"`
	Title         string     `json:"title"`
	Description   *string    `json:"description,omitempty"`
	StartAt       time.Time  `json:"startAt"`
	EndAt         time.Time  `json:"endAt"`
	Recurrence    string     `json:"recurrence"`
	RecurrenceEnd *time.Time `json:"recurrenceEnd,omitempty"`
	CreatedBy     *string    `json:"createdBy,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	// StatusPageUIDs are the status pages the window is published on; empty
	// means internal (no public page shows it).
	StatusPageUIDs []string `json:"statusPageUids"`
	// NotifySubscribers asks for the subscribers of those pages to be mailed
	// once, at publication; SubscribersNotifiedAt is when that happened.
	NotifySubscribers     bool       `json:"notifySubscribers"`
	SubscribersNotifiedAt *time.Time `json:"subscribersNotifiedAt,omitempty"`
	// Status is the canonical lifecycle of the window at response time:
	// "active", "upcoming", or "past". Read-only, server-computed.
	Status string `json:"status"`
	// NextOccurrences lists up to the next few concrete activations (currently
	// active one first). Read-only, server-computed.
	NextOccurrences []models.Occurrence `json:"nextOccurrences"`
}

// nextOccurrencesCount is how many upcoming occurrences responses surface
// (matches the frontend preview).
const nextOccurrencesCount = 3

// CreateRequest represents a request to create a new maintenance window.
type CreateRequest struct {
	// Slug is optional; ManagedBy is set by `sp apply` only (never decoded).
	Slug          *string    `json:"slug,omitempty"`
	ManagedBy     *string    `json:"-"`
	Title         string     `json:"title"`
	Description   *string    `json:"description"`
	StartAt       time.Time  `json:"startAt"`
	EndAt         time.Time  `json:"endAt"`
	Recurrence    string     `json:"recurrence"`
	RecurrenceEnd *time.Time `json:"recurrenceEnd"`
	// StatusPageUIDs lists the status pages to publish the window on; empty
	// keeps it internal. NotifySubscribers mails their subscribers once.
	StatusPageUIDs    []string `json:"statusPageUids"`
	NotifySubscribers bool     `json:"notifySubscribers"`
}

// UpdateRequest represents a request to update a maintenance window.
type UpdateRequest struct {
	Slug          *string    `json:"slug,omitempty"`
	ManagedBy     *string    `json:"-"`
	Title         *string    `json:"title,omitempty"`
	Description   *string    `json:"description,omitempty"`
	StartAt       *time.Time `json:"startAt,omitempty"`
	EndAt         *time.Time `json:"endAt,omitempty"`
	Recurrence    *string    `json:"recurrence,omitempty"`
	RecurrenceEnd *time.Time `json:"recurrenceEnd,omitempty"`
	// StatusPageUIDs replaces the published-on pages when present (nil =
	// unchanged, an empty list unpublishes). NotifySubscribers nil = unchanged.
	StatusPageUIDs    []string `json:"statusPageUids,omitempty"`
	NotifySubscribers *bool    `json:"notifySubscribers,omitempty"`

	// ClearDescription / ClearRecurrenceEnd are set when the JSON body carries
	// the key with an explicit null (absent key means "unchanged").
	ClearDescription   bool `json:"-"`
	ClearRecurrenceEnd bool `json:"-"`
}

// UnmarshalJSON decodes the request and records explicit nulls for the
// clearable fields.
func (r *UpdateRequest) UnmarshalJSON(data []byte) error {
	type plain UpdateRequest

	var decoded plain
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}

	*r = UpdateRequest(decoded)
	r.ClearDescription = isJSONNull(raw["description"])
	r.ClearRecurrenceEnd = isJSONNull(raw["recurrenceEnd"])

	return nil
}

func isJSONNull(value json.RawMessage) bool {
	return value != nil && string(bytes.TrimSpace(value)) == "null"
}

// SetChecksRequest represents a request to set the checks for a maintenance window.
type SetChecksRequest struct {
	CheckUIDs      []string `json:"checkUids"`
	CheckGroupUIDs []string `json:"checkGroupUids"`
}

// MaintenanceWindowCheckResponse represents a check association in API responses.
type MaintenanceWindowCheckResponse struct {
	UID           string  `json:"uid"`
	CheckUID      *string `json:"checkUid,omitempty"`
	CheckGroupUID *string `json:"checkGroupUid,omitempty"`
}

// ListMaintenanceWindows retrieves all maintenance windows for an organization.
func (s *Service) ListMaintenanceWindows(
	ctx context.Context, orgSlug, status string, limit int,
) ([]MaintenanceWindowResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	filter := models.ListMaintenanceWindowsFilter{
		Status: status,
		Limit:  limit,
	}

	windows, err := s.db.ListMaintenanceWindows(ctx, org.UID, filter)
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()

	responses := make([]MaintenanceWindowResponse, len(windows))
	for i, window := range windows {
		pageUIDs, errPages := s.db.ListMaintenanceWindowStatusPageUIDs(ctx, window.UID)
		if errPages != nil {
			return nil, errPages
		}

		responses[i] = convertWindowToResponse(window, pageUIDs, now)
	}

	return responses, nil
}

// CreateMaintenanceWindow creates a new maintenance window.
func (s *Service) CreateMaintenanceWindow(
	ctx context.Context, orgSlug string, req *CreateRequest,
) (MaintenanceWindowResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return MaintenanceWindowResponse{}, ErrOrganizationNotFound
	}

	if errValidate := validateCreateRequest(req); errValidate != nil {
		return MaintenanceWindowResponse{}, errValidate
	}

	pageUIDs, err := s.validateStatusPages(ctx, org.UID, req.StatusPageUIDs)
	if err != nil {
		return MaintenanceWindowResponse{}, err
	}

	window := models.NewMaintenanceWindow(org.UID, req.Title, req.StartAt, req.EndAt)
	window.NotifySubscribers = req.NotifySubscribers
	window.Description = req.Description
	window.RecurrenceEnd = req.RecurrenceEnd
	window.Slug = req.Slug
	window.ManagedBy = req.ManagedBy

	if req.Recurrence != "" {
		window.Recurrence = req.Recurrence
	}

	if err := s.db.CreateMaintenanceWindow(ctx, window); err != nil {
		return MaintenanceWindowResponse{}, err
	}

	if len(pageUIDs) > 0 {
		if err := s.db.SetMaintenanceWindowStatusPages(ctx, window.UID, pageUIDs); err != nil {
			return MaintenanceWindowResponse{}, err
		}
	}

	s.invalidatePages(org.UID)
	s.invalidateMaintenanceCache()
	s.maybeNotifySubscribers(ctx, org.UID, window, pageUIDs)

	audit.Record(ctx, s.db, org.UID, models.EventTypeMaintenanceWindowCreated,
		auditTarget(window), models.JSONMap{
			"start_at":      window.StartAt.UTC().Format(time.RFC3339),
			"end_at":        window.EndAt.UTC().Format(time.RFC3339),
			fieldRecurrence: window.Recurrence,
		})

	return convertWindowToResponse(s.refresh(ctx, org.UID, window), pageUIDs, time.Now().UTC()), nil
}

// refresh re-reads the window (the notified marker may have just been set);
// the in-memory copy is returned when the read fails.
func (s *Service) refresh(
	ctx context.Context, orgUID string, window *models.MaintenanceWindow,
) *models.MaintenanceWindow {
	if fresh, err := s.db.GetMaintenanceWindow(ctx, orgUID, window.UID); err == nil {
		return fresh
	}

	return window
}

// fieldRecurrence is the recurrence field name, shared by the validation
// messages and the audit payload.
const fieldRecurrence = "recurrence"

// auditTarget names a maintenance window for the audit trail.
func auditTarget(window *models.MaintenanceWindow) audit.Target {
	return audit.Target{Type: "maintenance_window", UID: window.UID, Name: window.Title}
}

// auditSnapshot is the scalar shape the audit trail diffs an update against.
func auditSnapshot(window *models.MaintenanceWindow) map[string]any {
	description := ""
	if window.Description != nil {
		description = *window.Description
	}

	recurrenceEnd := ""
	if window.RecurrenceEnd != nil {
		recurrenceEnd = window.RecurrenceEnd.UTC().Format(time.RFC3339)
	}

	return map[string]any{
		"title":          window.Title,
		"description":    description,
		"start_at":       window.StartAt.UTC().Format(time.RFC3339),
		"end_at":         window.EndAt.UTC().Format(time.RFC3339),
		fieldRecurrence:  window.Recurrence,
		"recurrence_end": recurrenceEnd,
	}
}

// GetMaintenanceWindow retrieves a single maintenance window by UID.
func (s *Service) GetMaintenanceWindow(
	ctx context.Context, orgSlug, uid string,
) (MaintenanceWindowResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return MaintenanceWindowResponse{}, ErrOrganizationNotFound
	}

	window, err := s.db.GetMaintenanceWindow(ctx, org.UID, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MaintenanceWindowResponse{}, ErrMaintenanceWindowNotFound
		}

		return MaintenanceWindowResponse{}, err
	}

	pageUIDs, err := s.db.ListMaintenanceWindowStatusPageUIDs(ctx, window.UID)
	if err != nil {
		return MaintenanceWindowResponse{}, err
	}

	return convertWindowToResponse(window, pageUIDs, time.Now().UTC()), nil
}

// UpdateMaintenanceWindow updates an existing maintenance window.
func (s *Service) UpdateMaintenanceWindow(
	ctx context.Context, orgSlug, uid string, req *UpdateRequest,
) (MaintenanceWindowResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return MaintenanceWindowResponse{}, ErrOrganizationNotFound
	}

	window, err := s.db.GetMaintenanceWindow(ctx, org.UID, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return MaintenanceWindowResponse{}, ErrMaintenanceWindowNotFound
		}

		return MaintenanceWindowResponse{}, err
	}

	if errValidate := validateUpdateRequest(window, req); errValidate != nil {
		return MaintenanceWindowResponse{}, errValidate
	}

	var newPageUIDs []string

	if req.StatusPageUIDs != nil {
		newPageUIDs, err = s.validateStatusPages(ctx, org.UID, req.StatusPageUIDs)
		if err != nil {
			return MaintenanceWindowResponse{}, err
		}
	}

	update := &models.MaintenanceWindowUpdate{
		NotifySubscribers: req.NotifySubscribers,
		Title:             req.Title,
		Description:       req.Description,
		StartAt:           req.StartAt,
		EndAt:             req.EndAt,
		Recurrence:        req.Recurrence,
		RecurrenceEnd:     req.RecurrenceEnd,
		Slug:              req.Slug,
		ManagedBy:         req.ManagedBy,

		ClearDescription:   req.ClearDescription,
		ClearRecurrenceEnd: req.ClearRecurrenceEnd,
	}

	if errUpdate := s.db.UpdateMaintenanceWindow(ctx, window.UID, update); errUpdate != nil {
		return MaintenanceWindowResponse{}, errUpdate
	}

	if req.StatusPageUIDs != nil {
		if errPages := s.db.SetMaintenanceWindowStatusPages(ctx, window.UID, newPageUIDs); errPages != nil {
			return MaintenanceWindowResponse{}, errPages
		}
	}

	s.invalidatePages(org.UID)
	s.invalidateMaintenanceCache()

	// Fetch updated window
	updatedWindow, errFetch := s.db.GetMaintenanceWindow(ctx, org.UID, window.UID)
	if errFetch != nil {
		return MaintenanceWindowResponse{}, errFetch
	}

	pageUIDs, errList := s.db.ListMaintenanceWindowStatusPageUIDs(ctx, window.UID)
	if errList != nil {
		return MaintenanceWindowResponse{}, errList
	}

	s.maybeNotifySubscribers(ctx, org.UID, updatedWindow, pageUIDs)
	updatedWindow = s.refresh(ctx, org.UID, updatedWindow)

	if changed, safe := audit.Changes(auditSnapshot(window), auditSnapshot(updatedWindow)); len(changed) > 0 {
		audit.Record(ctx, s.db, org.UID, models.EventTypeMaintenanceWindowUpdated,
			auditTarget(updatedWindow), audit.ChangePayload(changed, safe, nil, nil))
	}

	return convertWindowToResponse(updatedWindow, pageUIDs, time.Now().UTC()), nil
}

// DeleteMaintenanceWindow deletes a maintenance window by UID (soft delete).
func (s *Service) DeleteMaintenanceWindow(ctx context.Context, orgSlug, uid string) error {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return ErrOrganizationNotFound
	}

	window, err := s.db.GetMaintenanceWindow(ctx, org.UID, uid)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrMaintenanceWindowNotFound
		}

		return err
	}

	if err := s.db.DeleteMaintenanceWindow(ctx, org.UID, window.UID); err != nil {
		return err
	}

	s.invalidatePages(org.UID)
	s.invalidateMaintenanceCache()

	audit.Record(ctx, s.db, org.UID, models.EventTypeMaintenanceWindowDeleted, auditTarget(window), nil)

	return nil
}

// ListChecks retrieves the check associations for a maintenance window.
func (s *Service) ListChecks(
	ctx context.Context, orgSlug, windowUID string,
) ([]MaintenanceWindowCheckResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return nil, ErrOrganizationNotFound
	}

	// Verify window exists
	_, err = s.db.GetMaintenanceWindow(ctx, org.UID, windowUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrMaintenanceWindowNotFound
		}

		return nil, err
	}

	checks, err := s.db.ListMaintenanceWindowChecks(ctx, windowUID)
	if err != nil {
		return nil, err
	}

	responses := make([]MaintenanceWindowCheckResponse, len(checks))
	for i, check := range checks {
		responses[i] = MaintenanceWindowCheckResponse{
			UID:           check.UID,
			CheckUID:      check.CheckUID,
			CheckGroupUID: check.CheckGroupUID,
		}
	}

	return responses, nil
}

// SetChecks sets the check associations for a maintenance window.
func (s *Service) SetChecks(
	ctx context.Context, orgSlug, windowUID string, req SetChecksRequest,
) error {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return ErrOrganizationNotFound
	}

	// Verify window exists
	_, err = s.db.GetMaintenanceWindow(ctx, org.UID, windowUID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrMaintenanceWindowNotFound
		}

		return err
	}

	checkUIDs, err := s.validateUIDs(ctx, org.UID, "checkUids", req.CheckUIDs, s.checkExists)
	if err != nil {
		return err
	}

	groupUIDs, err := s.validateUIDs(ctx, org.UID, "checkGroupUids", req.CheckGroupUIDs, s.groupExists)
	if err != nil {
		return err
	}

	if err := s.db.SetMaintenanceWindowChecks(ctx, windowUID, checkUIDs, groupUIDs); err != nil {
		return err
	}

	s.invalidatePages(org.UID)
	// Re-associating checks is a write like any other (issue #1615): the UI
	// creates a window then PUTs its checks in a second request, and the
	// resolver cache filled between the two must not keep serving the
	// check-less window for up to CacheTTL.
	s.invalidateMaintenanceCache()

	// A window with zero attached checks suppresses NOTHING, so "who changed
	// the attachment set, and to how many" is exactly the fact an operator
	// needs after a page that should have been suppressed.
	audit.Record(ctx, s.db, org.UID, models.EventTypeMaintenanceWindowUpdated,
		audit.Target{Type: "maintenance_window", UID: windowUID},
		audit.ChangePayload(nil, nil, []string{"checks"}, models.JSONMap{
			"check_count":       len(checkUIDs),
			"check_group_count": len(groupUIDs),
		}))

	return nil
}

// validateUpdateRequest checks the recurrence and that the effective end (the
// request's, else the stored one) stays after the effective start.
func validateUpdateRequest(window *models.MaintenanceWindow, req *UpdateRequest) error {
	if req.Recurrence != nil && !isValidRecurrence(*req.Recurrence) {
		return ErrInvalidRecurrence
	}

	effectiveStart := window.StartAt
	if req.StartAt != nil {
		effectiveStart = *req.StartAt
	}

	effectiveEnd := window.EndAt
	if req.EndAt != nil {
		effectiveEnd = *req.EndAt
	}

	if !effectiveEnd.After(effectiveStart) {
		return ErrInvalidTimeRange
	}

	return nil
}

func validateCreateRequest(req *CreateRequest) error {
	if req.Title == "" {
		return ErrTitleRequired
	}

	if !req.EndAt.After(req.StartAt) {
		return ErrInvalidTimeRange
	}

	if req.Recurrence != "" && !isValidRecurrence(req.Recurrence) {
		return ErrInvalidRecurrence
	}

	return nil
}

func convertWindowToResponse(
	window *models.MaintenanceWindow, statusPageUIDs []string, now time.Time,
) MaintenanceWindowResponse {
	if statusPageUIDs == nil {
		statusPageUIDs = []string{}
	}

	return MaintenanceWindowResponse{
		StatusPageUIDs:        statusPageUIDs,
		NotifySubscribers:     window.NotifySubscribers,
		SubscribersNotifiedAt: window.SubscribersNotifiedAt,
		UID:                   window.UID,
		Slug:                  window.Slug,
		ManagedBy:             window.ManagedBy,
		Title:                 window.Title,
		Description:           window.Description,
		StartAt:               window.StartAt,
		EndAt:                 window.EndAt,
		Recurrence:            window.Recurrence,
		RecurrenceEnd:         window.RecurrenceEnd,
		CreatedBy:             window.CreatedBy,
		CreatedAt:             window.CreatedAt,
		UpdatedAt:             window.UpdatedAt,
		Status:                models.Status(window, now),
		NextOccurrences:       models.NextOccurrences(window, now, nextOccurrencesCount),
	}
}

// UnknownUIDError reports a check or check group uid that does not exist in the organization.
type UnknownUIDError struct {
	// Field is the request field with its index, e.g. "checkUids[1]".
	Field string
}

func (e *UnknownUIDError) Error() string {
	return e.Field + ": unknown uid"
}

func (s *Service) checkExists(ctx context.Context, orgUID, uid string) (bool, error) {
	_, err := s.db.GetCheck(ctx, orgUID, uid)
	// A template never runs: a maintenance window cannot target it (spec
	// 2026-12-17-30).
	if err == nil && db.IsTemplateCheck(ctx, s.db, uid) {
		return false, nil
	}

	return lookupFound(err)
}

func (s *Service) statusPageExists(ctx context.Context, orgUID, uid string) (bool, error) {
	_, err := s.db.GetStatusPage(ctx, orgUID, uid)

	return lookupFound(err)
}

// validateStatusPages checks every uid is a (non-deleted) status page of the
// organization and returns the deduplicated list.
func (s *Service) validateStatusPages(ctx context.Context, orgUID string, uids []string) ([]string, error) {
	return s.validateUIDs(ctx, orgUID, "statusPageUids", uids, s.statusPageExists)
}

// maybeNotifySubscribers mails the subscribers of the window's pages once, when
// the window asks for it, is published somewhere and still has an occurrence
// that has not ended. The marker is claimed atomically, so concurrent or
// repeated saves never send twice; pages added later are not notified.
func (s *Service) maybeNotifySubscribers(
	ctx context.Context, orgUID string, window *models.MaintenanceWindow, pageUIDs []string,
) {
	if s.notifier == nil || !window.NotifySubscribers || len(pageUIDs) == 0 || window.SubscribersNotifiedAt != nil {
		return
	}

	now := time.Now()
	if models.Status(window, now) == models.MaintenanceStatusPast {
		return
	}

	claimed, err := s.db.ClaimMaintenanceWindowNotification(ctx, window.UID, now)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to claim maintenance window notification",
			"windowUID", window.UID, "error", err)

		return
	}

	if !claimed {
		return
	}

	bgCtx := context.WithoutCancel(ctx)

	for _, pageUID := range pageUIDs {
		page, errPage := s.db.GetStatusPage(bgCtx, orgUID, pageUID)
		if errPage != nil {
			slog.ErrorContext(ctx, "Failed to load status page for maintenance notification",
				"windowUID", window.UID, "statusPageUID", pageUID, "error", errPage)

			continue
		}

		event := &statusupdates.SubscriberUpdateEvent{
			StatusPageUID:    page.UID,
			Kind:             statusupdates.SubscriberKindMaintenanceWindow,
			Title:            window.Title,
			BodyMarkdown:     maintenanceBody(window),
			PageName:         page.Name,
			PageLogoURL:      statuspageassets.PublicURL(page.Settings.LogoFileUID()),
			PageHideBranding: page.Settings.HideBranding(),
		}

		s.notifyWG.Add(1)

		go func() {
			defer s.notifyWG.Done()

			s.notifier.NotifyStatusUpdate(bgCtx, event)
		}()
	}
}

// maintenanceBody is the plain-text body of the announcement: description then
// the schedule (UTC, with the recurrence when there is one).
func maintenanceBody(window *models.MaintenanceWindow) string {
	const layout = "2006-01-02 15:04 MST"

	body := ""
	if window.Description != nil && *window.Description != "" {
		body = *window.Description + "\n\n"
	}

	body += fmt.Sprintf("%s - %s", window.StartAt.UTC().Format(layout), window.EndAt.UTC().Format(layout))

	if window.Recurrence != models.RecurrenceNone {
		body += " (" + window.Recurrence + ")"
	}

	return body
}

func (s *Service) groupExists(ctx context.Context, orgUID, uid string) (bool, error) {
	_, err := s.db.GetCheckGroup(ctx, orgUID, uid)

	return lookupFound(err)
}

func lookupFound(err error) (bool, error) {
	if err == nil {
		return true, nil
	}

	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}

	return false, err
}

// validateUIDs checks every uid exists in the org (not deleted) and returns the deduplicated list.
func (s *Service) validateUIDs(
	ctx context.Context, orgUID, field string, uids []string,
	exists func(ctx context.Context, orgUID, uid string) (bool, error),
) ([]string, error) {
	seen := make(map[string]struct{}, len(uids))
	result := make([]string, 0, len(uids))

	for idx, uid := range uids {
		if _, dup := seen[uid]; dup {
			continue
		}

		seen[uid] = struct{}{}

		if _, err := uuid.Parse(uid); err != nil {
			return nil, &UnknownUIDError{Field: fmt.Sprintf("%s[%d]", field, idx)}
		}

		ok, err := exists(ctx, orgUID, uid)
		if err != nil {
			return nil, err
		}

		if !ok {
			return nil, &UnknownUIDError{Field: fmt.Sprintf("%s[%d]", field, idx)}
		}

		result = append(result, uid)
	}

	return result, nil
}
