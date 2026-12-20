package events

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/csvsafe"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// Export formats.
const (
	FormatCSV    = "csv"
	FormatNDJSON = "ndjson"
)

const (
	// MaxExportWindow is the longest since..until span one export may cover.
	MaxExportWindow = 366 * 24 * time.Hour
	// exportBatchSize is how many rows are read, rendered and flushed at once.
	exportBatchSize = 500
)

// ExportOptions are the options of one streamed export.
type ExportOptions struct {
	// Filters are the Audit-page filters; Cursor, Size and Ascending are ignored.
	Filters ListEventsOptions
	Format  string
	// BatchSize overrides the default batch size (tests).
	BatchSize int
	// SkipAudit leaves the org.audit_log.exported event out: the evidence pack
	// records its own event, with the hashes of what it wrote.
	SkipAudit bool
}

// ExportEvents streams the trail matching opts, oldest first, one rendered batch
// at a time. Visibility rules are those of ListEvents, unchanged.
//
// The export is recorded as an audit event, then start is called (the handler
// writes its headers there), then emit once per batch. An error before start
// returns normally; one after it means the response is already under way.
func (s *Service) ExportEvents(
	ctx context.Context, orgSlug string, opts *ExportOptions,
	start func() error, emit func([]EventResponse) error,
) error {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return ErrOrganizationNotFound
	}

	filters := &opts.Filters
	isAdmin := s.IsOrgAdmin(ctx, org.UID, filters.Caller)

	filter := &models.ListEventsFilter{
		OrganizationUID:   org.UID,
		IncidentUID:       filters.IncidentUID,
		CheckUID:          filters.CheckUID,
		EventTypePrefixes: filters.EventTypePrefixes,
		ActorUID:          filters.ActorUID,
		TargetUID:         filters.TargetUID,
		TargetType:        filters.TargetType,
		TargetSearch:      filters.TargetSearch,
		Since:             filters.Since,
		Until:             filters.Until,
		Ascending:         true,
		Limit:             opts.BatchSize,
	}

	if filter.Limit <= 0 {
		filter.Limit = exportBatchSize
	}

	if !isAdmin {
		filter.ExcludeEventTypePrefixes = RestrictedEventTypePrefixes
		filter.OwnFailedLoginEmail = s.callerEmail(ctx, filters.Caller)
	} else {
		filter.SourceIP = filters.SourceIP
	}

	for _, typeStr := range filters.EventTypes {
		filter.EventTypes = append(filter.EventTypes, models.EventType(typeStr))
	}

	// Recorded before the first byte, so an aborted download is still on the trail.
	if !opts.SkipAudit {
		audit.Record(ctx, s.db, org.UID, models.EventTypeOrgAuditLogExported,
			audit.Target{Type: "organization", UID: org.UID, Name: org.Slug},
			exportPayload(opts, filter.SourceIP))
	}

	if err = start(); err != nil {
		return err
	}

	return s.streamBatches(ctx, org.UID, filter, isAdmin, emit)
}

func (s *Service) streamBatches(
	ctx context.Context, orgUID string, filter *models.ListEventsFilter, isAdmin bool,
	emit func([]EventResponse) error,
) error {
	for {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("export interrupted: %w", err)
		}

		batch, err := s.db.ListEvents(ctx, filter)
		if err != nil {
			return fmt.Errorf("failed to list events: %w", err)
		}

		if len(batch) == 0 {
			return nil
		}

		if err = emit(s.renderPage(ctx, orgUID, batch, isAdmin)); err != nil {
			return err
		}

		if len(batch) < filter.Limit {
			return nil
		}

		last := batch[len(batch)-1]
		filter.CursorTimestamp = &last.CreatedAt
		filter.CursorUID = &last.UID
	}
}

// exportPayload is what the export event records: the format, the window and
// the filters given. source_ip only when it was honored (admins). The target
// filters are prefixed filter_ because audit.Record reserves target_type /
// target_uid for the event's own target (the organization).
func exportPayload(opts *ExportOptions, honoredIP *string) models.JSONMap {
	filters := &opts.Filters
	payload := models.JSONMap{"format": opts.Format}

	if filters.Since != nil {
		payload["since"] = filters.Since.UTC().Format(time.RFC3339)
	}

	if filters.Until != nil {
		payload["until"] = filters.Until.UTC().Format(time.RFC3339)
	}

	if len(filters.EventTypePrefixes) > 0 {
		payload["type"] = strings.Join(filters.EventTypePrefixes, ",")
	}

	if len(filters.EventTypes) > 0 {
		payload["event_type"] = strings.Join(filters.EventTypes, ",")
	}

	for key, value := range map[string]*string{
		"actor_user_uid":     filters.ActorUID,
		"filter_target_type": filters.TargetType,
		"target":             filters.TargetSearch,
		"filter_target_uid":  filters.TargetUID,
		"source_ip":          honoredIP,
	} {
		if value != nil {
			payload[key] = *value
		}
	}

	return payload
}

// category is the family prefix of an event type, before the first dot.
func category(eventType string) string {
	family, _, _ := strings.Cut(eventType, ".")

	return family
}

// exportRow is the NDJSON line: the /events item plus its category.
type exportRow struct {
	EventResponse

	Category string `json:"category"`
}

// NDJSONWriter writes one JSON object per line.
type NDJSONWriter struct {
	enc *json.Encoder
}

// NewNDJSONWriter creates an NDJSON row writer.
func NewNDJSONWriter(out io.Writer) *NDJSONWriter {
	return &NDJSONWriter{enc: json.NewEncoder(out)}
}

// Write writes a batch.
func (w *NDJSONWriter) Write(batch []EventResponse) error {
	for i := range batch {
		row := exportRow{EventResponse: batch[i], Category: category(batch[i].EventType)}
		if err := w.enc.Encode(row); err != nil {
			return fmt.Errorf("write ndjson row: %w", err)
		}
	}

	return nil
}

// csvHeader is the column list of the CSV export.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var csvHeader = []string{
	"time", "event_type", "category", "actor_type", "actor_uid", "actor_name",
	"actor_email", "target_type", "target_uid", "target_name", "changed_fields",
	"source_ip", "user_agent", "event_uid", "incident_uid", "check_uid", "payload",
}

// CSVWriter writes the export as CSV, every cell neutralized against formula injection.
type CSVWriter struct {
	out *csv.Writer
}

// NewCSVWriter creates a CSV row writer and writes the header line.
func NewCSVWriter(out io.Writer) (*CSVWriter, error) {
	writer := &CSVWriter{out: csv.NewWriter(out)}

	if err := writer.out.Write(csvHeader); err != nil {
		return nil, fmt.Errorf("write csv header: %w", err)
	}

	writer.out.Flush()

	if err := writer.out.Error(); err != nil {
		return nil, fmt.Errorf("flush csv header: %w", err)
	}

	return writer, nil
}

// Write writes a batch and flushes the buffered CSV writer.
func (w *CSVWriter) Write(batch []EventResponse) error {
	for i := range batch {
		record := csvRecord(&batch[i])
		for j, cell := range record {
			record[j] = csvsafe.Neutralize(cell)
		}

		if err := w.out.Write(record); err != nil {
			return fmt.Errorf("write csv row: %w", err)
		}
	}

	w.out.Flush()

	if err := w.out.Error(); err != nil {
		return fmt.Errorf("flush csv: %w", err)
	}

	return nil
}

func csvRecord(item *EventResponse) []string {
	payloadString := func(key string) string {
		value, _ := item.Payload[key].(string)

		return value
	}

	targetName := payloadString("target_name")
	if item.TargetUserName != nil {
		targetName = *item.TargetUserName
	}

	payload := ""
	if len(item.Payload) > 0 {
		raw, _ := json.Marshal(item.Payload) //nolint:errchkjson // a redacted JSON payload always marshals
		payload = string(raw)
	}

	return []string{
		item.CreatedAt.UTC().Format(time.RFC3339), item.EventType, category(item.EventType),
		item.ActorType, deref(item.ActorUID), deref(item.ActorName), deref(item.ActorEmail),
		payloadString("target_type"), payloadString("target_uid"), targetName,
		strings.Join(changedFields(item.Payload), ";"),
		deref(item.SourceIP), deref(item.UserAgent),
		item.UID, deref(item.IncidentUID), deref(item.CheckUID), payload,
	}
}

// changedFields reads the payload's changed_fields list, as stored ([]string)
// or after a JSON round trip ([]any).
func changedFields(payload map[string]any) []string {
	switch fields := payload["changed_fields"].(type) {
	case []string:
		return fields
	case []any:
		out := make([]string, 0, len(fields))

		for _, field := range fields {
			if name, ok := field.(string); ok {
				out = append(out, name)
			}
		}

		return out
	default:
		return nil
	}
}

func deref(value *string) string {
	if value == nil {
		return ""
	}

	return *value
}
