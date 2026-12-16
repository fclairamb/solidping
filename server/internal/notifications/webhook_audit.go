package notifications

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"time"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/httpclientpool"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
)

// auditTypePrefix tells an audit event from an incident notification on one
// URL: `incident.*` exists as both (spec 2026-12-16-02 §9).
const auditTypePrefix = "audit."

// auditErrorBodyCap caps the response body kept in an error message.
const auditErrorBodyCap = 512

// AuditWebhookEnvelope is the Standard Webhooks envelope of an audit event.
type AuditWebhookEnvelope struct {
	Type      string                `json:"type"`
	Timestamp time.Time             `json:"timestamp"`
	Data      auditstream.WireEvent `json:"data"`
}

// WebhookAuditSink sends audit events to a webhook integration, one signed
// request per event.
type WebhookAuditSink struct{}

// MaxBatch is 1: one request per event.
func (WebhookAuditSink) MaxBatch() int { return 1 }

// Deliver sends the events in order and stops at the first failure.
func (WebhookAuditSink) Deliver(
	ctx context.Context, target *auditstream.Target, events []auditstream.WireEvent,
) (int, error) {
	for i := range events {
		if err := deliverAuditEvent(ctx, target, &events[i]); err != nil {
			return i, err
		}
	}

	return len(events), nil
}

// deliverAuditEvent sends one event. The URL is validated at each attempt; the
// webhook-id is the event uid (or uid.count for a fold follow-up), stable
// across retries; webhook-timestamp is the attempt time.
func deliverAuditEvent(ctx context.Context, target *auditstream.Target, event *auditstream.WireEvent) error {
	channel := target.Integration

	url, ok := channel.Settings["url"].(string)
	if !ok || url == "" {
		return ErrWebhookURLNotConfigured
	}

	if err := ValidateSenderURL(ctx, target.Guard, url); err != nil {
		return err
	}

	body, err := json.Marshal(AuditWebhookEnvelope{
		Type:      auditTypePrefix + event.EventType,
		Timestamp: event.CreatedAt.UTC(),
		Data:      *event,
	})
	if err != nil {
		return fmt.Errorf("marshaling audit event: %w", err)
	}

	sender := &WebhookSender{UpdateChannel: target.UpdateChannel}

	secrets, err := sender.ensureSecrets(ctx, nil, channel)
	if err != nil {
		return err
	}

	webhookID := event.ID()
	webhookTimestamp := strconv.FormatInt(time.Now().Unix(), 10)

	signature, err := signRequest(secrets, webhookID, webhookTimestamp, body)
	if err != nil {
		return err
	}

	req, err := buildWebhookRequest(ctx, url, body, channel.Settings,
		webhookHeaders{id: webhookID, timestamp: webhookTimestamp, signature: signature})
	if err != nil {
		return err
	}

	return sendAuditRequest(httpclientpool.NewGuardedClient(webhookTimeout, target.Guard), req, url)
}

// sendAuditRequest performs the request. A transport error is reported with
// the redacted URL only; a status >= 300 carries the status, the Retry-After
// hint and a capped body.
func sendAuditRequest(client *http.Client, req *http.Request, url string) error {
	resp, err := client.Do(req)
	if err != nil {
		var urlErr *neturl.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}

		return fmt.Errorf("sending to %s: %w", redactURL(url), err)
	}

	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode < http.StatusMultipleChoices {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, auditErrorBodyCap))

		return nil
	}

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, auditErrorBodyCap))

	return jobdef.ClassifyHTTPStatus(resp.StatusCode,
		jobdef.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
		fmt.Errorf("%w: status %d: %s", ErrWebhookRequestFailed, resp.StatusCode, string(respBody)))
}

// AuditSinkFor is the audit sink registry, by connection type: webhook,
// otlp-logs and syslog.
func AuditSinkFor(connType models.ConnectionType) (auditstream.Sink, bool) {
	if !models.CapabilitiesFor(connType).CanStreamAudit {
		return nil, false
	}

	switch connType { //nolint:exhaustive // only the streaming types have a sink.
	case models.ConnectionTypeWebhook:
		return WebhookAuditSink{}, true
	case models.ConnectionTypeOTLPLogs:
		return OTLPLogsAuditSink{}, true
	case models.ConnectionTypeSyslog:
		return SyslogAuditSink{pool: defaultSyslogPool}, true
	default:
		return nil, false
	}
}

// AuditTestSinkFor is the sink of the test endpoint: the delivery sink, except
// that syslog dials a fresh connection, sends, probes and closes, so the test
// proves host, port, TLS and framing.
func AuditTestSinkFor(connType models.ConnectionType) (auditstream.Sink, bool) {
	if connType == models.ConnectionTypeSyslog {
		return SyslogAuditSink{}, true
	}

	return AuditSinkFor(connType)
}
