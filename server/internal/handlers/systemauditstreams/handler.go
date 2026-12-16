// Package systemauditstreams serves the status of the server-wide audit
// streams to the operator (spec 2026-12-16-07 §4): read-only, super admin
// only. The configuration is the environment; there is no setup form.
package systemauditstreams

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/integrations"
	"github.com/fclairamb/solidping/server/internal/httpx"
)

// maxPendingCount caps the pending count, like the integration streams.
const maxPendingCount = 1000

// ErrStreamNotFound is a sink with no enabled server-wide stream.
var ErrStreamNotFound = errors.New("no server-wide audit stream for this sink")

// StreamResponse is one server-wide stream: its sink, its categories and
// its delivery status (the status object of the integration streams). No
// secret and no file content.
type StreamResponse struct {
	Sink       string                          `json:"sink"`
	Categories []string                        `json:"categories"`
	Status     *integrations.AuditStreamStatus `json:"status"`
}

// Service reads the server-wide streams.
type Service struct {
	db  db.Service
	now func() time.Time
}

// NewService builds the service.
func NewService(dbService db.Service) *Service {
	return &Service{db: dbService, now: time.Now}
}

// List returns the enabled server-wide streams, in sink order.
func (s *Service) List(ctx context.Context) ([]StreamResponse, error) {
	streams, err := s.db.ListSystemAuditStreams(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]StreamResponse, 0, len(streams))

	for _, stream := range streams {
		if !stream.Enabled || stream.SystemSink == nil {
			continue
		}

		out = append(out, s.response(ctx, stream))
	}

	slices.SortFunc(out, func(a, b StreamResponse) int {
		return slices.Index(models.SystemSinks(), a.Sink) - slices.Index(models.SystemSinks(), b.Sink)
	})

	return out, nil
}

// Retry makes the stream of a sink due now.
func (s *Service) Retry(ctx context.Context, sink string) error {
	stream, err := s.db.GetAuditStreamBySystemSink(ctx, sink)
	if err != nil {
		return err
	}

	if stream == nil || !stream.Enabled {
		return ErrStreamNotFound
	}

	now := s.now()

	return s.db.UpdateAuditStreamConfig(ctx, stream.UID, &models.AuditStreamConfigUpdate{NextAttemptAt: &now})
}

func (s *Service) response(ctx context.Context, stream *models.AuditStream) StreamResponse {
	status := &integrations.AuditStreamStatus{
		State:               integrations.AuditStreamStateActive,
		LastSuccessAt:       stream.LastSuccessAt,
		ConsecutiveFailures: stream.ConsecutiveFailures,
		FailingSince:        stream.FailingSince,
		NextAttemptAt:       stream.NextAttemptAt,
	}

	if stream.ConsecutiveFailures > 0 {
		status.State = integrations.AuditStreamStateFailing
		status.LastError = lastError(stream)
	}

	if stream.CursorUID != "" {
		lastEventAt := stream.CursorAt
		status.LastEventAt = &lastEventAt
	}

	if pending, err := s.db.ListEventsAcrossOrganizations(ctx,
		auditstream.EventFilter(stream, maxPendingCount)); err == nil {
		count := len(pending)
		status.PendingCount = &count

		if count > 0 {
			oldest := pending[0].CreatedAt
			status.OldestPendingAt = &oldest
		}
	}

	categories := stream.Categories
	if categories == nil {
		categories = []string{}
	}

	return StreamResponse{Sink: *stream.SystemSink, Categories: categories, Status: status}
}

// lastError is the last delivery error of a failing stream, nil when none
// was recorded.
func lastError(stream *models.AuditStream) *integrations.AuditStreamError {
	if stream.LastError == nil || stream.LastErrorAt == nil {
		return nil
	}

	out := &integrations.AuditStreamError{At: *stream.LastErrorAt, Error: *stream.LastError}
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

// Handler serves GET /api/v1/system/audit-streams and
// POST /api/v1/system/audit-streams/:sink/retry. The routes are behind
// RequireSuperAdmin.
type Handler struct {
	base.HandlerBase

	svc *Service
}

// NewHandler builds the handler.
func NewHandler(svc *Service, cfg *config.Config) *Handler {
	return &Handler{HandlerBase: base.NewHandlerBase(cfg), svc: svc}
}

// List returns the server-wide streams.
func (h *Handler) List(writer http.ResponseWriter, req *http.Request) error {
	streams, err := h.svc.List(req.Context())
	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, map[string]any{"data": streams})
}

// Retry makes a stream due now. 404 when the sink has no enabled stream.
func (h *Handler) Retry(writer http.ResponseWriter, req *http.Request) error {
	err := h.svc.Retry(req.Context(), httpx.Param(req, "sink"))
	if errors.Is(err, ErrStreamNotFound) {
		return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeNotFound, err.Error())
	}

	if err != nil {
		return h.WriteInternalError(writer, req, err)
	}

	writer.WriteHeader(http.StatusNoContent)

	return nil
}
