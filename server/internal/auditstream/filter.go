package auditstream

import (
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// EventFilter is the forward read of a stream: the events of its org after its
// cursor, oldest first, in its categories plus the events about its own
// integration, minus the never-streamed types (spec 2026-12-16-02 §5).
func EventFilter(stream *models.AuditStream, limit int) *models.ListEventsFilter {
	cursorAt := stream.CursorAt

	// A stream that has delivered nothing yet has no event uid in its cursor:
	// it reads every event from its enable time on. The store compares the
	// cursor with events.uid, a uuid column on PostgreSQL, where an empty
	// string is not a value ("invalid input syntax for type uuid"). The nil
	// UUID sorts before every event uid on both stores.
	cursorUID := stream.CursorUID
	if cursorUID == "" {
		cursorUID = uuid.Nil.String()
	}

	filter := &models.ListEventsFilter{
		Ascending:                true,
		CursorTimestamp:          &cursorAt,
		CursorUID:                &cursorUID,
		EventTypePrefixes:        slices.Clone(stream.Categories),
		ExcludeEventTypePrefixes: models.AuditStreamExcludedPrefixes(),
		ExcludeEventTypes:        models.AuditStreamExcludedTypes(),
		Limit:                    limit,
	}

	if stream.OrganizationUID != nil {
		filter.OrganizationUID = *stream.OrganizationUID
	}

	if stream.IntegrationUID != nil {
		filter.AlsoTargetUID = *stream.IntegrationUID
		filter.AlsoTargetEventTypes = models.AuditStreamSelfTypes()
	}

	// A stopping stream delivers up to and including its last word.
	if stream.StopAfterAt != nil {
		until := stream.StopAfterAt.Add(time.Millisecond)
		filter.Until = &until
	}

	return filter
}

// ValidateCategories reports the first unknown category name, "" when every
// name is a known family.
func ValidateCategories(categories []string) string {
	for _, name := range categories {
		if !models.IsEventCategory(name) {
			return name
		}
	}

	return ""
}

// NormalizeCategories returns a sorted, de-duplicated copy.
func NormalizeCategories(categories []string) []string {
	out := slices.Clone(categories)
	slices.Sort(out)

	return slices.Compact(out)
}
