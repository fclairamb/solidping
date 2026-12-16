package integrations

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/notifications"
)

// Audit stream errors (spec 2026-12-16-02 §10).
var (
	// ErrInvalidAuditStream is a 400 on the auditStream block.
	ErrInvalidAuditStream = errors.New("invalid audit stream")
	// ErrAuditStreamNotFound is a 404: the integration has no stream.
	ErrAuditStreamNotFound = errors.New("audit stream not found")
)

// Audit stream states of the API.
const (
	AuditStreamStateActive   = "active"
	AuditStreamStateFailing  = "failing"
	AuditStreamStatePaused   = "paused"
	AuditStreamStateStopping = "stopping"

	pausedIntegrationDisabled = "integration_disabled"
	pausedTypeDisabled        = "type_disabled_on_server"

	// maxPendingCount caps pendingCount.
	maxPendingCount = 1000

	// Sources of LastDeliveryError.
	deliverySourceNotification = "notification"
	deliverySourceAuditStream  = "audit_stream"

	payloadKeyCategories = "categories"
)

// AuditStreamRequest is the auditStream block of a create or a PATCH.
// Categories nil means "omitted"; an empty, non-nil slice is explicit.
type AuditStreamRequest struct {
	Enabled    *bool    `json:"enabled,omitempty"`
	Categories []string `json:"categories"`
}

// AuditStreamResponse is the auditStream block of an integration.
type AuditStreamResponse struct {
	Enabled    bool               `json:"enabled"`
	Categories []string           `json:"categories"`
	Status     *AuditStreamStatus `json:"status,omitempty"`
}

// AuditStreamStatus is the delivery state of an enabled (or stopping) stream.
type AuditStreamStatus struct {
	State string `json:"state"`
	// PausedReason is integration_disabled or type_disabled_on_server when
	// State is paused.
	PausedReason string `json:"pausedReason,omitempty"`
	// StopReason is set when State is stopping.
	StopReason          string            `json:"stopReason,omitempty"`
	LastSuccessAt       *time.Time        `json:"lastSuccessAt,omitempty"`
	LastEventAt         *time.Time        `json:"lastEventAt,omitempty"`
	ConsecutiveFailures int               `json:"consecutiveFailures"`
	FailingSince        *time.Time        `json:"failingSince,omitempty"`
	NextAttemptAt       time.Time         `json:"nextAttemptAt"`
	LastError           *AuditStreamError `json:"lastError,omitempty"`
	// PendingCount (capped at 1000) and OldestPendingAt are computed on the
	// detail endpoint only.
	PendingCount    *int       `json:"pendingCount,omitempty"`
	OldestPendingAt *time.Time `json:"oldestPendingAt,omitempty"`
}

// AuditStreamError is the last failed attempt of a stream.
type AuditStreamError struct {
	At             time.Time `json:"at"`
	EventUID       string    `json:"eventUid,omitempty"`
	EventType      string    `json:"eventType,omitempty"`
	Error          string    `json:"error"`
	HTTPStatusCode int       `json:"httpStatusCode,omitempty"`
}

// validateAuditStreamRequest refuses an auditStream block the type cannot
// honor, an unknown category, or an enable with an explicitly empty set.
func validateAuditStreamRequest(connType models.ConnectionType, req *AuditStreamRequest) error {
	if req == nil {
		return nil
	}

	if !models.CapabilitiesFor(connType).CanStreamAudit {
		return fmt.Errorf("%w: a %s integration cannot stream audit events", ErrInvalidAuditStream, connType)
	}

	if unknown := auditstream.ValidateCategories(req.Categories); unknown != "" {
		return fmt.Errorf("%w: unknown category %q", ErrInvalidAuditStream, unknown)
	}

	if req.Enabled != nil && *req.Enabled && req.Categories != nil && len(req.Categories) == 0 {
		return fmt.Errorf("%w: categories cannot be empty when the stream is enabled", ErrInvalidAuditStream)
	}

	return nil
}

// auditStreamEvent records an event about the stream of an integration and
// returns its time (now when the write failed).
func auditStreamEvent(
	ctx context.Context, s *Service, conn *models.Integration, eventType models.EventType, payload models.JSONMap,
) time.Time {
	evt := audit.Record(ctx, s.db, conn.OrganizationUID, eventType, auditTarget(conn), payload)
	if evt == nil {
		return time.Now()
	}

	return evt.CreatedAt
}

// applyAuditStream writes the stream row and its audit event after the
// integration write succeeded. A nil request leaves the stream untouched.
func (s *Service) applyAuditStream(ctx context.Context, conn *models.Integration, req *AuditStreamRequest) error {
	if req == nil {
		return nil
	}

	stream, err := s.db.GetAuditStreamByIntegration(ctx, conn.UID)
	if err != nil {
		return err
	}

	categories := req.Categories
	if categories != nil {
		categories = auditstream.NormalizeCategories(categories)
	}

	active := stream != nil && stream.Enabled && !stoppingFor(stream, models.AuditStreamStopDisabled)

	switch {
	case req.Enabled != nil && *req.Enabled && !active:
		return s.enableAuditStream(ctx, conn, stream, categories)
	case req.Enabled != nil && !*req.Enabled:
		if !active {
			return s.keepAuditStreamCategories(ctx, stream, categories)
		}

		at := auditStreamEvent(ctx, s, conn, models.EventTypeIntegrationAuditStreamDisabled,
			models.JSONMap{auditKeyIntegrationType: string(conn.Type)})
		now := time.Now()

		return s.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
			SetStop: true, StopAfterAt: at, StopReason: models.AuditStreamStopDisabled, NextAttemptAt: &now,
		})
	case active && categories != nil:
		return s.updateAuditStreamCategories(ctx, conn, stream, categories)
	default:
		return nil
	}
}

// enableAuditStream starts a stream at the enable time (§4): its own
// `enabled` event is the first it delivers.
func (s *Service) enableAuditStream(
	ctx context.Context, conn *models.Integration, stream *models.AuditStream, categories []string,
) error {
	if categories == nil {
		categories = models.DefaultAuditStreamCategories()
		if stream != nil && len(stream.Categories) > 0 {
			categories = stream.Categories
		}
	}

	enabledAt := auditStreamEvent(ctx, s, conn, models.EventTypeIntegrationAuditStreamEnabled, models.JSONMap{
		auditKeyIntegrationType: string(conn.Type),
		payloadKeyCategories:    categories,
	})

	if stream == nil {
		return s.db.CreateAuditStream(ctx,
			models.NewAuditStream(conn.OrganizationUID, conn.UID, categories, enabledAt))
	}

	enabled := true
	now := time.Now()
	update := &models.AuditStreamConfigUpdate{
		Enabled: &enabled, Categories: categories, ClearStop: true, NextAttemptAt: &now,
	}

	// A stream whose disable was still delivering its last word continues
	// from its cursor; a stopped one starts afresh from now.
	if !stream.Enabled {
		update.Restart = true
		update.CursorAt = enabledAt
	}

	return s.db.UpdateAuditStreamConfig(ctx, stream.UID, update)
}

// updateAuditStreamCategories records the change of an active stream's
// categories. Narrowing needs no last word: this event about the stream is
// always delivered (§5).
func (s *Service) updateAuditStreamCategories(
	ctx context.Context, conn *models.Integration, stream *models.AuditStream, categories []string,
) error {
	current := auditstream.NormalizeCategories(stream.Categories)
	if slices.Equal(current, categories) {
		return nil
	}

	added := []string{}
	removed := []string{}

	for _, name := range categories {
		if !slices.Contains(current, name) {
			added = append(added, name)
		}
	}

	for _, name := range current {
		if !slices.Contains(categories, name) {
			removed = append(removed, name)
		}
	}

	if err := s.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
		Categories: categories,
	}); err != nil {
		return err
	}

	auditStreamEvent(ctx, s, conn, models.EventTypeIntegrationAuditStreamUpdated, models.JSONMap{
		"categories_added":   added,
		"categories_removed": removed,
	})

	return nil
}

// keepAuditStreamCategories stores the selection of a stream that stays off,
// so a manifest naming it applies once. No event: nothing is streamed.
func (s *Service) keepAuditStreamCategories(
	ctx context.Context, stream *models.AuditStream, categories []string,
) error {
	if stream == nil || categories == nil || slices.Equal(auditstream.NormalizeCategories(stream.Categories), categories) {
		return nil
	}

	return s.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{Categories: categories})
}

func stoppingFor(stream *models.AuditStream, reason string) bool {
	return stream.StopAfterAt != nil && stream.StopReason != nil && *stream.StopReason == reason
}

// onIntegrationUpdated follows an integration edit (§4, §7): the stream is due
// now, a disable leaves a last word, a re-enable clears a pending pause.
// eventAt is the time of the integration.updated event (zero when none).
func (s *Service) onIntegrationUpdated(
	ctx context.Context, before, after *models.Integration, eventAt time.Time,
) error {
	stream, err := s.db.GetAuditStreamByIntegration(ctx, after.UID)
	if err != nil || stream == nil {
		return err
	}

	now := time.Now()
	update := &models.AuditStreamConfigUpdate{NextAttemptAt: &now}

	switch {
	case before.Enabled && !after.Enabled && stream.Enabled && stream.StopAfterAt == nil:
		if eventAt.IsZero() {
			eventAt = now
		}

		update.SetStop = true
		update.StopAfterAt = eventAt
		update.StopReason = models.AuditStreamStopIntegrationDisabled
	case !before.Enabled && after.Enabled && stoppingFor(stream, models.AuditStreamStopIntegrationDisabled):
		update.ClearStop = true
	}

	return s.db.UpdateAuditStreamConfig(ctx, stream.UID, update)
}

// onIntegrationDeleted follows an integration delete (§7): an active stream
// delivers up to the integration.deleted event, then its row goes; any other
// stream row goes now.
func (s *Service) onIntegrationDeleted(ctx context.Context, conn *models.Integration, eventAt time.Time) error {
	stream, err := s.db.GetAuditStreamByIntegration(ctx, conn.UID)
	if err != nil || stream == nil {
		return err
	}

	if !stream.Enabled || !auditstream.Usable(conn, s.appConfig) {
		return s.db.DeleteAuditStream(ctx, stream.UID)
	}

	now := time.Now()

	return s.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
		SetStop: true, StopAfterAt: eventAt, StopReason: models.AuditStreamStopIntegrationDeleted, NextAttemptAt: &now,
	})
}

// auditStreamResponse renders a stream. detail adds the pending count.
func (s *Service) auditStreamResponse(
	ctx context.Context, conn *models.Integration, stream *models.AuditStream, detail bool,
) *AuditStreamResponse {
	resp := &AuditStreamResponse{Enabled: stream.Enabled, Categories: stream.Categories}
	if resp.Categories == nil {
		resp.Categories = []string{}
	}

	if !stream.Enabled {
		return resp
	}

	status := &AuditStreamStatus{
		State:               AuditStreamStateActive,
		LastSuccessAt:       stream.LastSuccessAt,
		ConsecutiveFailures: stream.ConsecutiveFailures,
		FailingSince:        stream.FailingSince,
		NextAttemptAt:       stream.NextAttemptAt,
		LastError:           streamError(stream),
	}

	if stream.CursorUID != "" {
		lastEventAt := stream.CursorAt
		status.LastEventAt = &lastEventAt
	}

	switch {
	case stream.StopAfterAt != nil:
		status.State = AuditStreamStateStopping
		if stream.StopReason != nil {
			status.StopReason = *stream.StopReason
		}
	case !conn.Enabled:
		status.State = AuditStreamStatePaused
		status.PausedReason = pausedIntegrationDisabled
	case !s.appConfig.IntegrationTypeAllowed(string(conn.Type)):
		status.State = AuditStreamStatePaused
		status.PausedReason = pausedTypeDisabled
	case stream.ConsecutiveFailures > 0:
		status.State = AuditStreamStateFailing
	}

	if detail {
		s.fillPending(ctx, stream, status)
	}

	resp.Status = status

	return resp
}

// fillPending counts the events waiting after the cursor (capped).
func (s *Service) fillPending(ctx context.Context, stream *models.AuditStream, status *AuditStreamStatus) {
	pending, err := s.db.ListEvents(ctx, auditstream.EventFilter(stream, maxPendingCount))
	if err != nil {
		return
	}

	count := len(pending)
	status.PendingCount = &count

	if count > 0 {
		oldest := pending[0].CreatedAt
		status.OldestPendingAt = &oldest
	}
}

func streamError(stream *models.AuditStream) *AuditStreamError {
	if stream.ConsecutiveFailures == 0 || stream.LastError == nil || stream.LastErrorAt == nil {
		return nil
	}

	out := &AuditStreamError{At: *stream.LastErrorAt, Error: *stream.LastError}

	if stream.LastErrorEventUID != nil {
		out.EventUID = *stream.LastErrorEventUID
	}

	if stream.LastErrorEventType != nil {
		out.EventType = *stream.LastErrorEventType
	}

	if stream.LastErrorStatus != nil {
		out.HTTPStatusCode = *stream.LastErrorStatus
	}

	return out
}

// mergeDeliveryError returns the more recent of the notification failure and
// the stream failure, so a failing stream shows the existing badge.
func mergeDeliveryError(notification *LastDeliveryError, stream *models.AuditStream) *LastDeliveryError {
	if notification != nil {
		notification.Source = deliverySourceNotification
	}

	if stream == nil || !stream.Enabled {
		return notification
	}

	streamErr := streamError(stream)
	if streamErr == nil {
		return notification
	}

	if notification != nil && notification.At.After(streamErr.At) {
		return notification
	}

	return &LastDeliveryError{
		At: streamErr.At, EventType: streamErr.EventType, Error: streamErr.Error,
		HTTPStatusCode: streamErr.HTTPStatusCode, Source: deliverySourceAuditStream,
	}
}

// decorate adds the stream block and the delivery error to a response.
func (s *Service) decorate(
	ctx context.Context, resp *IntegrationResponse, conn *models.Integration, stream *models.AuditStream, detail bool,
) {
	resp.LastDeliveryError = mergeDeliveryError(s.lastDeliveryError(ctx, conn.OrganizationUID, conn.UID), stream)

	if stream != nil {
		resp.AuditStream = s.auditStreamResponse(ctx, conn, stream, detail)
	}
}

// loadStreamChannel resolves an integration that can stream audit events.
func (s *Service) loadStreamChannel(
	ctx context.Context, orgSlug, connectionUID string,
) (*models.Integration, error) {
	conn, err := s.loadChannel(ctx, orgSlug, connectionUID)
	if err != nil {
		return nil, err
	}

	if !models.CapabilitiesFor(conn.Type).CanStreamAudit {
		return nil, fmt.Errorf("%w: a %s integration cannot stream audit events", ErrInvalidAuditStream, conn.Type)
	}

	return conn, nil
}

// TestAuditStream sends one synthetic event through the sink, synchronously.
// It is not written to the events table, and works whether or not the stream
// is enabled.
func (s *Service) TestAuditStream(
	ctx context.Context, orgSlug, connectionUID string,
) (*IntegrationTestResult, error) {
	conn, err := s.loadStreamChannel(ctx, orgSlug, connectionUID)
	if err != nil {
		return nil, err
	}

	if policyErr := s.checkTypePolicy(conn.Type); policyErr != nil {
		return nil, policyErr
	}

	org, err := s.db.GetOrganization(ctx, conn.OrganizationUID)
	if err != nil {
		return nil, err
	}

	effective, err := s.loadDecryptedSettings(ctx, conn)
	if err != nil {
		return nil, err
	}

	conn.Settings = models.JSONMap(effective)

	sink, _ := notifications.AuditTestSinkFor(conn.Type)
	event := auditstream.NewTestEvent(ctx, events.NewService(s.db), org, conn.UID,
		audit.ActorFromContext(ctx).UserUID, time.Now())
	target := &auditstream.Target{
		Integration: conn,
		Guard:       s.egressGuard(),
		BaseURL:     s.baseURL(),
		UpdateChannel: func(ctx context.Context, channel *models.Integration) error {
			return s.persistChannelSettings(ctx, channel, channel.Settings)
		},
	}

	start := time.Now()
	_, sendErr := sink.Deliver(ctx, target, []auditstream.WireEvent{event})
	result := &IntegrationTestResult{Success: sendErr == nil, DurationMs: time.Since(start).Milliseconds()}

	if sendErr != nil {
		result.Error = auditstream.CapError(sendErr.Error())

		var statusErr *jobdef.HTTPStatusError
		if errors.As(sendErr, &statusErr) {
			result.StatusCode = statusErr.StatusCode
		}

		return result, nil
	}

	result.StatusCode = http.StatusOK

	return result, nil
}

// loadStream resolves the stream of an integration of the org.
func (s *Service) loadStream(
	ctx context.Context, orgSlug, connectionUID string,
) (*models.Integration, *models.AuditStream, error) {
	conn, err := s.loadChannel(ctx, orgSlug, connectionUID)
	if err != nil {
		return nil, nil, err
	}

	stream, err := s.db.GetAuditStreamByIntegration(ctx, conn.UID)
	if err != nil {
		return nil, nil, err
	}

	if stream == nil {
		return nil, nil, ErrAuditStreamNotFound
	}

	return conn, stream, nil
}

// RetryAuditStream makes the stream due now instead of at its backoff.
func (s *Service) RetryAuditStream(ctx context.Context, orgSlug, connectionUID string) error {
	_, stream, err := s.loadStream(ctx, orgSlug, connectionUID)
	if err != nil {
		return err
	}

	now := time.Now()

	return s.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{NextAttemptAt: &now})
}

// SkipAuditStream moves the cursor to now: the only way an event is ever not
// delivered on purpose. It records integration.audit_stream.skipped, which
// the receiver gets next.
func (s *Service) SkipAuditStream(ctx context.Context, orgSlug, connectionUID string) error {
	conn, stream, err := s.loadStream(ctx, orgSlug, connectionUID)
	if err != nil {
		return err
	}

	skipped, err := s.db.ListEvents(ctx, auditstream.EventFilter(stream, auditstream.MaxSkippedCount))
	if err != nil {
		return err
	}

	now := time.Now()
	skippedAt := now

	if evt := auditstream.RecordSkipped(ctx, s.db, conn, auditstream.SkipReasonAdmin,
		stream.CursorAt, now, len(skipped)); evt != nil {
		skippedAt = evt.CreatedAt
	}

	return s.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{
		Restart: true, CursorAt: skippedAt, NextAttemptAt: &now,
	})
}

// headerNamePattern is an RFC 9110 token.
var headerNamePattern = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

// prepareSecretHeaders validates the secretHeaders of webhook or otlp-logs settings and
// resolves the empty values of a PATCH to the stored ones. stored is nil on
// create. An emptied set is removed. Returns the settings to write.
func prepareSecretHeaders(settings, stored map[string]any) (map[string]any, error) {
	raw, present := settings[notifications.SettingsKeySecretHeaders]
	if !present || raw == nil {
		return settings, nil
	}

	incoming, ok := raw.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%w: secretHeaders must be an object of strings", ErrInvalidSettings)
	}

	previous, _ := stored[notifications.SettingsKeySecretHeaders].(map[string]any)
	resolved := make(map[string]any, len(incoming))

	for name, value := range incoming {
		str, isString := value.(string)
		if !isString {
			return nil, fmt.Errorf("%w: secretHeaders.%s must be a string", ErrInvalidSettings, name)
		}

		if str == "" {
			if kept, ok := previous[name].(string); ok && kept != "" {
				resolved[name] = kept
			}

			continue
		}

		resolved[name] = str
	}

	out := maps.Clone(settings)
	if len(resolved) == 0 {
		out[notifications.SettingsKeySecretHeaders] = nil

		return out, nil
	}

	out[notifications.SettingsKeySecretHeaders] = resolved

	return out, nil
}

// validateSecretHeaders checks the effective secretHeaders: valid names, no
// header the sender sets itself (the webhook's signing headers, the OTLP
// sink's content headers), no name also in the plain headers, no line break.
func validateSecretHeaders(connType models.ConnectionType, effective map[string]any) error {
	secret, _ := effective[notifications.SettingsKeySecretHeaders].(map[string]any)
	plain, _ := effective["headers"].(map[string]any)
	reserved, reservedName := reservedHeader(connType)

	for name, value := range secret {
		if !headerNamePattern.MatchString(name) {
			return fmt.Errorf("%w: secretHeaders: %q is not a valid header name", ErrInvalidSettings, name)
		}

		if reserved(name) {
			return fmt.Errorf("%w: secretHeaders cannot set %s %s", ErrInvalidSettings, reservedName, name)
		}

		for plainName := range plain {
			if strings.EqualFold(plainName, name) {
				return fmt.Errorf("%w: header %s is in both headers and secretHeaders", ErrInvalidSettings, name)
			}
		}

		if str, _ := value.(string); strings.ContainsAny(str, "\r\n") {
			return fmt.Errorf("%w: secretHeaders.%s contains a line break", ErrInvalidSettings, name)
		}
	}

	return nil
}

// secretHeaderNames lists the sealed header names, sorted.
func secretHeaderNames(effective map[string]any) []string {
	secret, _ := effective[notifications.SettingsKeySecretHeaders].(map[string]any)
	if len(secret) == 0 {
		return nil
	}

	names := slices.Collect(maps.Keys(secret))
	slices.Sort(names)

	return names
}
