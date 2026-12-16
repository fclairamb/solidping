package otlp

import (
	"time"

	"go.opentelemetry.io/otel/attribute"
	otellog "go.opentelemetry.io/otel/log"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
)

// LogRecord renders a description as an OpenTelemetry API record, for the
// server-wide stream that emits through the SDK (spec 2026-12-16-07 §2). The
// name, time, severity, body and attributes are those of Record.
func (d *Description) LogRecord(observed time.Time) otellog.Record {
	var record otellog.Record

	record.SetEventName(d.EventName)
	record.SetTimestamp(d.Time)
	record.SetObservedTimestamp(observed)
	record.SetSeverity(apiSeverity(d.Severity))
	record.SetSeverityText(d.SeverityText)
	record.SetBody(attribute.StringValue(d.Body))

	attrs := make([]attribute.KeyValue, 0, len(d.Attributes))

	for i := range d.Attributes {
		attr := &d.Attributes[i]

		switch attr.Kind {
		case KindStrings:
			attrs = append(attrs, attribute.StringSlice(attr.Key, attr.Strings))
		case KindInt:
			attrs = append(attrs, attribute.Int64(attr.Key, attr.Int))
		case KindString:
			attrs = append(attrs, attribute.String(attr.Key, attr.String))
		}
	}

	record.AddAttributes(attrs...)

	return record
}

// apiSeverity maps the two audit severities to the API's.
func apiSeverity(number logspb.SeverityNumber) otellog.Severity {
	if number == logspb.SeverityNumber_SEVERITY_NUMBER_WARN {
		return otellog.SeverityWarn
	}

	return otellog.SeverityInfo
}
