// Package webpush provides Web Push notification sending support (VAPID + Push API).
package webpush

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	webpushgo "github.com/SherClockHolmes/webpush-go"
)

// ErrSubscriptionGone is returned when the push service reports the
// subscription is no longer valid (HTTP 404 or 410). The caller must
// soft-delete the corresponding UserContact or prune it from channel Settings.
var ErrSubscriptionGone = errors.New("webpush: subscription gone")

// ErrPushServiceError is returned when the push service responds with an
// unexpected non-2xx, non-404/410 status code.
var ErrPushServiceError = errors.New("webpush: push service error")

// EventTest is the Event of a test push.
const EventTest = "test"

// Message is the payload sent via Web Push. The dashboard's service worker reads
// the first three fields; the Android app also reads the others, to pick a
// notification channel and to group the notifications of one incident.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"` // incident or check URL to open on click
	// Event is the incident event type (incident.created, ...) or EventTest.
	Event string `json:"event,omitempty"`
	// IncidentUID names the incident the push is about.
	IncidentUID string `json:"incidentUid,omitempty"`
	// Critical marks an outage that needs a human now: the Android app may ring
	// through Do Not Disturb for it. A degraded incident is never critical.
	Critical bool `json:"critical,omitempty"`
	// Urgent asks the push service to deliver at once, waking a sleeping phone
	// (RFC 8030 Urgency: high). It is a delivery header, not part of the payload.
	Urgent bool `json:"-"`
}

// Options holds the VAPID credentials and subject required for signing pushes.
type Options struct {
	VAPIDPublicKey  string
	VAPIDPrivateKey string
	// Subject is the VAPID subject — a mailto: or URL string as required by the spec.
	Subject string
}

const (
	// smallRecordSize is the size every body is padded to when the payload fits.
	// Apple caps a push at 4 KB, and the iPhone app's relay carries the body in
	// base64: the library's default of 4096 bytes would not go through.
	smallRecordSize = 2816
	// smallPayloadMax is the largest payload that fits smallRecordSize, with
	// room for the encryption header, the tag and the delimiter.
	smallPayloadMax = 2700
)

// recordSize returns the record size for a payload; 0 is the library default.
func recordSize(payloadLen int) uint32 {
	if payloadLen <= smallPayloadMax {
		return smallRecordSize
	}

	return 0
}

// Send encrypts msg and POSTs it to the push service endpoint encoded in
// subscriptionJSON (a JSON-serialized PushSubscription from the browser).
// Returns ErrSubscriptionGone for 404/410 responses.
func Send(ctx context.Context, opts Options, subscriptionJSON string, msg *Message) error {
	payload, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("webpush: marshal message: %w", err)
	}

	sub := &webpushgo.Subscription{}

	if parseErr := json.Unmarshal([]byte(subscriptionJSON), sub); parseErr != nil {
		return fmt.Errorf("webpush: parse subscription: %w", parseErr)
	}

	urgency := webpushgo.UrgencyNormal
	if msg.Urgent {
		urgency = webpushgo.UrgencyHigh
	}

	resp, sendErr := webpushgo.SendNotificationWithContext(ctx, payload, sub, &webpushgo.Options{
		VAPIDPublicKey:  opts.VAPIDPublicKey,
		VAPIDPrivateKey: opts.VAPIDPrivateKey,
		Subscriber:      opts.Subject,
		TTL:             86400,
		Urgency:         urgency,
		RecordSize:      recordSize(len(payload)),
	})
	if sendErr != nil {
		return fmt.Errorf("webpush: send: %w", sendErr)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return ErrSubscriptionGone
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: status %d", ErrPushServiceError, resp.StatusCode)
	}

	return nil
}
