package models

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
)

// Section column count bounds (spec 2026-12-03-04).
const (
	SectionColumnsMin = 1
	SectionColumnsMax = 3
)

// ErrSectionColumnsOutOfRange is returned for a column count outside 1..3.
var ErrSectionColumnsOutOfRange = errors.New("columns must be between 1 and 3")

// ErrStatusPageSectionSettingsScanType is returned when
// StatusPageSectionSettings.Scan receives a value of an unexpected SQL type.
var ErrStatusPageSectionSettingsScanType = errors.New("unsupported type for StatusPageSectionSettings.Scan")

// StatusPageSectionSettings is the typed decode target for
// status_page_sections.settings (Postgres jsonb / SQLite text).
type StatusPageSectionSettings struct {
	// Columns is how many columns the public page lays the section's rows out
	// in (1..3). nil means 1.
	Columns *int `json:"columns,omitempty"`
	// CollapsedByDefault makes the public page start the section closed, unless
	// it is not fully operational (spec 2026-12-03-05, moved from the legacy
	// collapsed_by_default column). nil means false.
	CollapsedByDefault *bool `json:"collapsedByDefault,omitempty"`
}

// EffectiveColumns returns the column count, 1 when unset.
func (s StatusPageSectionSettings) EffectiveColumns() int {
	if s.Columns == nil {
		return SectionColumnsMin
	}

	return *s.Columns
}

// Validate rejects a column count outside 1..3.
func (s StatusPageSectionSettings) Validate() error {
	if s.Columns != nil && (*s.Columns < SectionColumnsMin || *s.Columns > SectionColumnsMax) {
		return ErrSectionColumnsOutOfRange
	}

	return nil
}

// PatchJSON is the JSON merge patch both engines apply to the stored settings:
// only the keys that are set, so an unset field never clears a stored value.
func (s StatusPageSectionSettings) PatchJSON() string {
	data, err := json.Marshal(s)
	if err != nil {
		// Two optional scalars cannot fail to marshal.
		return "{}"
	}

	return string(data)
}

// Value implements driver.Valuer; the zero value is "{}".
func (s StatusPageSectionSettings) Value() (driver.Value, error) {
	return s.PatchJSON(), nil
}

// Scan implements sql.Scanner for both engines.
func (s *StatusPageSectionSettings) Scan(value any) error {
	if value == nil {
		return nil
	}

	var data []byte

	switch v := value.(type) {
	case []byte:
		data = v
	case string:
		data = []byte(v)
	default:
		return fmt.Errorf("%w: %T", ErrStatusPageSectionSettingsScanType, value)
	}

	if len(data) == 0 {
		return nil
	}

	return json.Unmarshal(data, s)
}
