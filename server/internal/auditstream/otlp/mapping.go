// Package otlp maps audit events to OpenTelemetry log records (spec
// 2026-12-16-05 §3). The mapping is a contract: customers query and alert on
// these names. The per-organization OTLP logs sink and the server-wide OTLP
// stream both build their requests here.
package otlp

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
	// The pinned semantic conventions (v1.26.0) have no user.* group yet: it
	// arrived in v1.27.0, with the names used here.
	semconvuser "go.opentelemetry.io/otel/semconv/v1.27.0"
	collogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Names of the contract.
const (
	// DefaultServiceName keeps audit records apart from the server's own logs
	// (service.name "solidping") in backends that index by service.
	DefaultServiceName = "solidping-audit"
	// ScopeName is the instrumentation scope of every record.
	ScopeName = "solidping.audit"
	// EventNamePrefix starts the event_name of every record.
	EventNamePrefix = "solidping.audit."
)

// Attribute names of a record.
const (
	AttrEventUID          = "solidping.event.uid"
	AttrEventType         = "solidping.event.type"
	AttrEventCategory     = "solidping.event.category"
	AttrOrganizationUID   = "solidping.organization.uid"
	AttrOrganizationSlug  = "solidping.organization.slug"
	AttrActorType         = "solidping.actor.type"
	AttrTargetType        = "solidping.target.type"
	AttrTargetUID         = "solidping.target.uid"
	AttrTargetName        = "solidping.target.name"
	AttrChangedFields     = "solidping.changed_fields"
	AttrIncidentUID       = "solidping.incident.uid"
	AttrCheckUID          = "solidping.check.uid"
	AttrLoginFailedCount  = "solidping.login_failed.count"
	payloadKeyTargetType  = "target_type"
	payloadKeyTargetUID   = "target_uid"
	payloadKeyTargetName  = "target_name"
	payloadKeyChanged     = "changed_fields"
	payloadKeyFailedCount = "count"
)

// Options are the values of a request that do not come from the events.
type Options struct {
	// ServiceName is the service.name resource attribute (default
	// DefaultServiceName).
	ServiceName string
	// Version is the server version: service.version and the scope version.
	Version string
	// Observed is the time of the attempt (observed_time_unix_nano).
	Observed time.Time
}

// BuildRequest returns the ExportLogsServiceRequest of a batch: one resource,
// one scope, one record per event, in order.
func BuildRequest(events []auditstream.WireEvent, opts Options) (*collogspb.ExportLogsServiceRequest, error) {
	serviceName := opts.ServiceName
	if serviceName == "" {
		serviceName = DefaultServiceName
	}

	records := make([]*logspb.LogRecord, 0, len(events))

	for i := range events {
		record, err := Record(&events[i], opts.Observed)
		if err != nil {
			return nil, err
		}

		records = append(records, record)
	}

	return &collogspb.ExportLogsServiceRequest{
		ResourceLogs: []*logspb.ResourceLogs{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				stringAttr(string(semconv.ServiceNameKey), serviceName),
				stringAttr(string(semconv.ServiceVersionKey), opts.Version),
			}},
			ScopeLogs: []*logspb.ScopeLogs{{
				Scope:      &commonpb.InstrumentationScope{Name: ScopeName, Version: opts.Version},
				LogRecords: records,
			}},
		}},
	}, nil
}

// Description is the neutral form of one mapped event: what both the
// protobuf builder (the per-organization sink) and the OpenTelemetry SDK
// emitter (the server-wide stream) send, so the two cannot drift.
type Description struct {
	// EventName is EventNamePrefix + the event type.
	EventName string
	// Time is the event's created_at.
	Time time.Time
	// Severity is the shared audit level mapped to OTLP: WARN or INFO.
	Severity     logspb.SeverityNumber
	SeverityText string
	// Body is the wire event as compact JSON.
	Body string
	// Attributes are in a fixed order, without the empty ones.
	Attributes []Attribute
}

// Attribute is one record attribute: exactly one of String, Strings and Int
// is meaningful, by Kind.
type Attribute struct {
	Key     string
	Kind    AttributeKind
	String  string
	Strings []string
	Int     int64
}

// AttributeKind is the value type of an Attribute.
type AttributeKind int

// The value types of an Attribute.
const (
	KindString AttributeKind = iota
	KindStrings
	KindInt
)

// Describe maps one event. Every string is valid UTF-8: invalid bytes become
// U+FFFD, as in the JSON body.
func Describe(event *auditstream.WireEvent) (*Description, error) {
	body, err := json.Marshal(event)
	if err != nil {
		return nil, fmt.Errorf("marshaling audit event %s: %w", event.UID, err)
	}

	number, text := severityOf(event.EventType)

	return &Description{
		EventName:    EventNamePrefix + event.EventType,
		Time:         event.CreatedAt,
		Severity:     number,
		SeverityText: text,
		Body:         string(body),
		Attributes:   describeAttributes(event),
	}, nil
}

// Record maps one event. The body is the wire event as compact JSON, byte for
// byte what the webhook sends in `data`.
func Record(event *auditstream.WireEvent, observed time.Time) (*logspb.LogRecord, error) {
	desc, err := Describe(event)
	if err != nil {
		return nil, err
	}

	return &logspb.LogRecord{
		TimeUnixNano:         unixNano(desc.Time),
		ObservedTimeUnixNano: unixNano(observed),
		EventName:            desc.EventName,
		SeverityNumber:       desc.Severity,
		SeverityText:         desc.SeverityText,
		Body:                 &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: desc.Body}},
		Attributes:           protoAttributes(desc.Attributes),
	}, nil
}

// severityOf maps the shared audit level to OTLP. OTLP has no "notice": it is
// INFO.
func severityOf(eventType string) (logspb.SeverityNumber, string) {
	if auditstream.Severity(eventType) == auditstream.LevelWarning {
		return logspb.SeverityNumber_SEVERITY_NUMBER_WARN, "WARN"
	}

	return logspb.SeverityNumber_SEVERITY_NUMBER_INFO, "INFO"
}

// describeAttributes returns the attributes of an event, in a fixed order,
// without the ones the event has no value for.
func describeAttributes(event *auditstream.WireEvent) []Attribute {
	var out []Attribute

	add := func(key, value string) {
		if value != "" {
			out = append(out, Attribute{Key: key, Kind: KindString, String: validUTF8(value)})
		}
	}

	add(AttrEventUID, event.UID)
	add(AttrEventType, event.EventType)
	add(AttrEventCategory, event.Category)
	add(AttrOrganizationUID, event.Organization.UID)
	add(AttrOrganizationSlug, event.Organization.Slug)
	add(AttrActorType, event.ActorType)
	add(string(semconvuser.UserIDKey), deref(event.ActorUID))
	add(string(semconvuser.UserFullNameKey), deref(event.ActorName))
	add(string(semconvuser.UserEmailKey), deref(event.ActorEmail))
	add(string(semconv.ClientAddressKey), deref(event.SourceIP))
	add(string(semconv.UserAgentOriginalKey), deref(event.UserAgent))
	add(AttrTargetType, payloadString(event.Payload, payloadKeyTargetType))
	add(AttrTargetUID, payloadString(event.Payload, payloadKeyTargetUID))
	add(AttrTargetName, payloadString(event.Payload, payloadKeyTargetName))

	if fields := payloadStrings(event.Payload, payloadKeyChanged); len(fields) > 0 {
		values := make([]string, 0, len(fields))
		for _, field := range fields {
			values = append(values, validUTF8(field))
		}

		out = append(out, Attribute{Key: AttrChangedFields, Kind: KindStrings, Strings: values})
	}

	add(AttrIncidentUID, deref(event.IncidentUID))
	add(AttrCheckUID, deref(event.CheckUID))

	if event.EventType == string(models.EventTypeAuthLoginFailed) {
		if count, ok := payloadInt(event.Payload, payloadKeyFailedCount); ok {
			out = append(out, Attribute{Key: AttrLoginFailedCount, Kind: KindInt, Int: count})
		}
	}

	return out
}

// protoAttributes renders the attributes as OTLP protobuf key-values.
func protoAttributes(attrs []Attribute) []*commonpb.KeyValue {
	out := make([]*commonpb.KeyValue, 0, len(attrs))

	for i := range attrs {
		attr := &attrs[i]

		switch attr.Kind {
		case KindStrings:
			values := make([]*commonpb.AnyValue, 0, len(attr.Strings))
			for _, value := range attr.Strings {
				values = append(values, &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: value}})
			}

			out = append(out, &commonpb.KeyValue{Key: attr.Key, Value: &commonpb.AnyValue{
				Value: &commonpb.AnyValue_ArrayValue{ArrayValue: &commonpb.ArrayValue{Values: values}},
			}})
		case KindInt:
			out = append(out, &commonpb.KeyValue{Key: attr.Key, Value: &commonpb.AnyValue{
				Value: &commonpb.AnyValue_IntValue{IntValue: attr.Int},
			}})
		case KindString:
			out = append(out, stringAttr(attr.Key, attr.String))
		}
	}

	return out
}

// validUTF8 replaces invalid bytes with U+FFFD: protobuf strings must be
// valid UTF-8, and a user agent that is not would make the whole request
// unencodable and stop the stream.
func validUTF8(value string) string {
	return strings.ToValidUTF8(value, "\uFFFD")
}

// stringAttr builds a string attribute. Protobuf strings must be valid
// UTF-8: a user agent that is not would make the whole request unencodable
// and stop the stream, so invalid bytes become U+FFFD, as in the JSON body.
func stringAttr(key, value string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: key, Value: &commonpb.AnyValue{
		Value: &commonpb.AnyValue_StringValue{StringValue: strings.ToValidUTF8(value, "\uFFFD")},
	}}
}

func unixNano(at time.Time) uint64 {
	if at.IsZero() {
		return 0
	}

	return uint64(at.UnixNano())
}

func deref(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}

func payloadString(payload map[string]any, key string) string {
	str, _ := payload[key].(string)

	return str
}

// payloadStrings reads a string array, decoded ([]any) or built in memory
// ([]string).
func payloadStrings(payload map[string]any, key string) []string {
	switch values := payload[key].(type) {
	case []string:
		return values
	case []any:
		out := make([]string, 0, len(values))

		for _, value := range values {
			if str, ok := value.(string); ok {
				out = append(out, str)
			}
		}

		return out
	default:
		return nil
	}
}

// payloadInt reads a number, decoded (float64, json.Number) or built in
// memory (int, int64).
func payloadInt(payload map[string]any, key string) (int64, bool) {
	switch value := payload[key].(type) {
	case int:
		return int64(value), true
	case int64:
		return value, true
	case float64:
		return int64(value), true
	case json.Number:
		parsed, err := strconv.ParseInt(value.String(), 10, 64)

		return parsed, err == nil
	default:
		return 0, false
	}
}
