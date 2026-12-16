// Package auditstream delivers an organization's audit trail to a receiver it
// configured (a SIEM), in order and at least once (spec 2026-12-16-02).
//
// There is no outbox: the events table is already the ordered, redacted and
// retained record, so a stream is a cursor on it. A delivery job reads the
// settled events after the cursor, hands them to the sink of the
// integration's type, and moves the cursor only past what the receiver
// accepted.
package auditstream

import (
	"context"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
)

// TestEventType is the type of the synthetic event the test endpoint sends.
// It is never written to the events table.
const TestEventType = "integration.audit_stream.test"

// WireOrganization names the organization an event belongs to.
type WireOrganization struct {
	UID  string `json:"uid"`
	Slug string `json:"slug"`
}

// WireEvent is the one JSON shape every sink sends: the GET /events item as an
// org admin reads it, plus its category and its organization.
type WireEvent struct {
	events.EventResponse

	Category     string           `json:"category"`
	Organization WireOrganization `json:"organization"`

	// DeliveryID is the deduplication key the receiver sees: the event uid,
	// or "<uid>.<count>" for a failed sign-in follow-up (§6). Never encoded.
	DeliveryID string `json:"-"`
}

// ID returns the deduplication key of the delivery.
func (w *WireEvent) ID() string {
	if w.DeliveryID != "" {
		return w.DeliveryID
	}

	return w.UID
}

// Renderer is the admin rendering of events.Service.
type Renderer interface {
	RenderAsAdmin(ctx context.Context, orgUID string, events []*models.Event) []events.EventResponse
}

// BuildWireEvents renders events for a sink, in the order given.
func BuildWireEvents(
	ctx context.Context, renderer Renderer, org *models.Organization, rows []*models.Event,
) []WireEvent {
	rendered := renderer.RenderAsAdmin(ctx, org.UID, rows)
	out := make([]WireEvent, 0, len(rendered))

	for i := range rendered {
		out = append(out, WireEvent{
			EventResponse: rendered[i],
			Category:      models.EventCategory(rendered[i].EventType),
			Organization:  WireOrganization{UID: org.UID, Slug: org.Slug},
		})
	}

	return out
}

// NewTestEvent builds the synthetic event of the test endpoint: a random uid,
// the caller as actor (rendered like any event), never written to the events
// table.
func NewTestEvent(
	ctx context.Context, renderer Renderer, org *models.Organization, integrationUID, actorUID string, now time.Time,
) WireEvent {
	evt := models.NewEvent(org.UID, TestEventType, models.ActorTypeSystem)
	evt.CreatedAt = now.UTC()
	evt.Payload = models.JSONMap{"target_type": "integration", "target_uid": integrationUID}

	if actorUID != "" {
		evt.ActorType = models.ActorTypeUser
		evt.ActorUID = &actorUID
	}

	return BuildWireEvents(ctx, renderer, org, []*models.Event{evt})[0]
}
