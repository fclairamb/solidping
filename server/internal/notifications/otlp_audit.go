package notifications

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	neturl "net/url"
	"strings"
	"time"

	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	"google.golang.org/protobuf/proto"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/auditstream/otlp"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/httpclientpool"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/version"
)

// OTLP logs sink (spec 2026-12-16-05 §2).
const (
	// otlpMaxBatch is the number of records of one export request.
	otlpMaxBatch = 100
	otlpTimeout  = 30 * time.Second
	// otlpResponseCap bounds the response body read on a 2xx.
	otlpResponseCap = 64 << 10

	// OTLPCompressionGzip (the default) and OTLPCompressionNone are the
	// values of the compression setting.
	OTLPCompressionGzip = "gzip"
	OTLPCompressionNone = "none"

	contentTypeProtobuf = "application/x-protobuf"
)

var (
	// ErrOTLPURLNotConfigured is returned when the integration has no URL.
	ErrOTLPURLNotConfigured = newConfigError("otlp logs url not configured", "URL")
	// ErrOTLPRequestFailed wraps a refused export request.
	ErrOTLPRequestFailed = errors.New("otlp logs export failed")
	// ErrOTLPRecordsRejected is a 2xx whose partial_success rejected records.
	ErrOTLPRecordsRejected = errors.New("the receiver rejected")
)

// otlpLogsSettings are the settings of an otlp-logs integration.
type otlpLogsSettings struct {
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers"`
	SecretHeaders map[string]string `json:"secretHeaders"`
	Compression   string            `json:"compression"`
	ServiceName   string            `json:"serviceName"`
}

// parseOTLPLogsSettings reads the settings, ignoring values of the wrong type.
func parseOTLPLogsSettings(settings models.JSONMap) otlpLogsSettings {
	out := otlpLogsSettings{
		Headers:       stringValues(settings[settingsKeyHeaders]),
		SecretHeaders: stringValues(settings[SettingsKeySecretHeaders]),
	}
	out.URL, _ = settings["url"].(string)
	out.Compression, _ = settings["compression"].(string)
	out.ServiceName, _ = settings["serviceName"].(string)

	return out
}

func stringValues(raw any) map[string]string {
	values, _ := raw.(map[string]any)
	out := make(map[string]string, len(values))

	for k, v := range values {
		if str, ok := v.(string); ok {
			out[k] = str
		}
	}

	return out
}

// IsReservedOTLPHeader reports whether the OTLP sink sets the header itself,
// so neither headers nor secretHeaders may (case-insensitive).
func IsReservedOTLPHeader(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "content-type", "content-encoding", "content-length", "user-agent":
		return true
	default:
		return false
	}
}

// IsValidOTLPCompression reports whether a compression setting is accepted
// (empty means the default, gzip).
func IsValidOTLPCompression(value string) bool {
	return value == "" || value == OTLPCompressionGzip || value == OTLPCompressionNone
}

// OTLPLogsAuditSink exports audit events as OpenTelemetry logs over
// OTLP/HTTP, binary protobuf, one ExportLogsServiceRequest per batch.
type OTLPLogsAuditSink struct{}

// MaxBatch is 100 records per request.
func (OTLPLogsAuditSink) MaxBatch() int { return otlpMaxBatch }

// Deliver exports the batch. OTLP accepts or refuses a request as a whole: the
// answer is every event, or none.
func (OTLPLogsAuditSink) Deliver(
	ctx context.Context, target *auditstream.Target, events []auditstream.WireEvent,
) (int, error) {
	settings := parseOTLPLogsSettings(target.Integration.Settings)
	if settings.URL == "" {
		return 0, ErrOTLPURLNotConfigured
	}

	if err := ValidateSenderURL(ctx, target.Guard, settings.URL); err != nil {
		return 0, err
	}

	req, err := otlp.BuildRequest(events, otlp.Options{
		ServiceName: settings.ServiceName, Version: version.Get().Version, Observed: time.Now(),
	})
	if err != nil {
		return 0, err
	}

	body, err := proto.Marshal(req)
	if err != nil {
		return 0, fmt.Errorf("encoding otlp logs request: %w", err)
	}

	httpReq, err := buildOTLPRequest(ctx, &settings, body)
	if err != nil {
		return 0, err
	}

	client := httpclientpool.NewGuardedClient(otlpTimeout, target.Guard)
	if err := sendOTLPRequest(client, httpReq, settings.URL, len(events), target.Logger); err != nil {
		return 0, err
	}

	return len(events), nil
}

// buildOTLPRequest builds the POST: the body compressed unless compression is
// none, the plain headers then the secret ones, never a reserved header.
func buildOTLPRequest(ctx context.Context, settings *otlpLogsSettings, body []byte) (*http.Request, error) {
	gzipped := settings.Compression != OTLPCompressionNone
	if gzipped {
		var buf bytes.Buffer

		// Writing to a bytes.Buffer cannot fail.
		writer := gzip.NewWriter(&buf)
		_, _ = writer.Write(body)
		_ = writer.Close()

		body = buf.Bytes()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, settings.URL, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("creating otlp logs request: %w", err)
	}

	for _, headers := range []map[string]string{settings.Headers, settings.SecretHeaders} {
		for k, v := range headers {
			if !IsReservedOTLPHeader(k) {
				req.Header.Set(k, v)
			}
		}
	}

	req.Header.Set("Content-Type", contentTypeProtobuf)
	req.Header.Set("User-Agent", "SolidPing/1.0")

	if gzipped {
		req.Header.Set("Content-Encoding", OTLPCompressionGzip)
	}

	return req, nil
}

// sendOTLPRequest performs the export. A 2xx is accepted unless its decoded
// ExportLogsServiceResponse rejected records; a body that is not one (empty,
// JSON) is accepted. Anything else fails, Retry-After honored, the error
// carrying the status and a capped body, never a header.
func sendOTLPRequest(client *http.Client, req *http.Request, url string, total int, logger *slog.Logger) error {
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

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, auditErrorBodyCap))

		return jobdef.ClassifyHTTPStatus(resp.StatusCode,
			jobdef.ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			fmt.Errorf("%w: status %d: %s", ErrOTLPRequestFailed, resp.StatusCode, string(respBody)))
	}

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, otlpResponseCap))

	var decoded collogspb.ExportLogsServiceResponse
	if strings.Contains(resp.Header.Get("Content-Type"), "json") || proto.Unmarshal(respBody, &decoded) != nil {
		return nil
	}

	partial := decoded.GetPartialSuccess()
	if partial.GetRejectedLogRecords() > 0 {
		return fmt.Errorf("%w %d of %d records: %s", ErrOTLPRecordsRejected,
			partial.GetRejectedLogRecords(), total, partial.GetErrorMessage())
	}

	if partial.GetErrorMessage() != "" && logger != nil {
		logger.DebugContext(req.Context(), "OTLP receiver accepted the audit records with a message",
			"message", partial.GetErrorMessage())
	}

	return nil
}
