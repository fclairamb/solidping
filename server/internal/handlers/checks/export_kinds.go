package checks

import "time"

// Spec 2026-11-21-01: the export / apply document carries three more resource
// kinds next to `checks`. Each is optional; an absent or empty array means
// "this manifest does not manage that kind" (apply never prunes a kind the
// manifest does not mention). Cross-references are by slug and resolved after
// the checks of the same manifest.

// Plan entry kinds.
const (
	KindCheck             = "check"
	KindChannel           = "channel"
	KindMaintenanceWindow = "maintenanceWindow"
	KindStatusPage        = "statusPage"
)

// ExportChannel is a notification channel (integration) in a manifest. It is
// matched on Slug, which apply stamps on the row. Secret settings are
// references (`${env:NAME}`, `${param:key}`), resolved when the manifest is
// applied; an export never carries a secret value.
type ExportChannel struct {
	Slug      string         `json:"slug"`
	Name      string         `json:"name"`
	Type      string         `json:"type"`
	Enabled   *bool          `json:"enabled,omitempty"`
	IsDefault *bool          `json:"isDefault,omitempty"`
	Settings  map[string]any `json:"settings,omitempty"`
	// AuditStream is the audit stream of the channel (spec 2026-12-16-02).
	// Absent: untouched by apply.
	AuditStream *ExportAuditStream `json:"auditStream,omitempty"`
}

// ExportAuditStream is the audit stream of a channel in a manifest.
// Categories omitted on enable means the default set.
type ExportAuditStream struct {
	Enabled    bool     `json:"enabled"`
	Categories []string `json:"categories,omitempty"`
}

// ExportMaintenanceWindow is a maintenance window in a manifest, matched on
// Slug. Checks lists the slugs of the checks it covers.
type ExportMaintenanceWindow struct {
	Slug          string     `json:"slug"`
	Title         string     `json:"title"`
	Description   string     `json:"description,omitempty"`
	StartAt       time.Time  `json:"startAt"`
	EndAt         time.Time  `json:"endAt"`
	Recurrence    string     `json:"recurrence,omitempty"`
	RecurrenceEnd *time.Time `json:"recurrenceEnd,omitempty"`
	Checks        []string   `json:"checks,omitempty"`
	// StatusPages are the slugs of the status pages the window is published
	// on. nil leaves the window's pages alone, a non-nil list is authoritative
	// (an empty list unpublishes). NotifySubscribers nil leaves the flag alone.
	StatusPages       []string `json:"statusPages,omitempty"`
	NotifySubscribers *bool    `json:"notifySubscribers,omitempty"`
}

// ExportStatusPage is a status page in a manifest, matched on Slug. A nil
// Sections leaves the page's sections alone; a non-nil list is authoritative
// (sections absent from it are removed).
type ExportStatusPage struct {
	Slug             string `json:"slug"`
	Name             string `json:"name"`
	Description      string `json:"description,omitempty"`
	Visibility       string `json:"visibility,omitempty"`
	Enabled          *bool  `json:"enabled,omitempty"`
	IsDefault        *bool  `json:"isDefault,omitempty"`
	ShowAvailability *bool  `json:"showAvailability,omitempty"`
	ShowResponseTime *bool  `json:"showResponseTime,omitempty"`
	Language         string `json:"language,omitempty"`
	// MaintenanceUpcomingDays / MaintenancePastDays are the horizons of the
	// public maintenance blocks (0..90, 0 hides). nil leaves them alone.
	MaintenanceUpcomingDays *int `json:"maintenanceUpcomingDays,omitempty"`
	MaintenancePastDays     *int `json:"maintenancePastDays,omitempty"`
	// RefreshIntervalSeconds is the public refresh interval (0, 15, 30, 60, 300);
	// nil leaves it alone, and exports omit it when it is the default (30).
	RefreshIntervalSeconds *int                      `json:"refreshIntervalSeconds,omitempty"`
	Sections               []ExportStatusPageSection `json:"sections,omitempty"`
}

// ExportStatusPageSection is one section of a status page; Checks are check
// slugs, in display order.
type ExportStatusPageSection struct {
	Slug   string   `json:"slug"`
	Name   string   `json:"name"`
	Checks []string `json:"checks,omitempty"`
	// Settings are the section's display settings; absent keeps the default
	// (or, on an existing section, what is stored).
	Settings *ExportSectionSettings `json:"settings,omitempty"`
}

// ExportSectionSettings is the exported display settings of a section.
type ExportSectionSettings struct {
	// Columns is the number of columns (1..3); nil leaves it alone.
	Columns *int `json:"columns,omitempty"`
	// CollapsedByDefault starts the section closed on the public page; nil
	// leaves it alone.
	CollapsedByDefault *bool `json:"collapsedByDefault,omitempty"`
}

// ExportKnowledge is the context and notes of a check or a group in a
// manifest (spec 2026-12-11-11). Apply upserts the context and each note by
// its title; it never deletes one that is absent.
type ExportKnowledge struct {
	Context *ExportKnowledgeContext `json:"context,omitempty"`
	Notes   []ExportKnowledgeNote   `json:"notes,omitempty"`
}

// ExportKnowledgeContext is a context: Markdown and the optional fields
// (owner, access, logs, criticality).
type ExportKnowledgeContext struct {
	Body   string            `json:"body"`
	Fields map[string]string `json:"fields,omitempty"`
}

// ExportKnowledgeNote is a note, keyed by its title.
type ExportKnowledgeNote struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Archived bool   `json:"archived,omitempty"`
}

// ExportGroupKnowledge is the knowledge of one existing check group.
type ExportGroupKnowledge struct {
	Slug      string           `json:"slug"`
	Knowledge *ExportKnowledge `json:"knowledge,omitempty"`
}

// HasOnlyChecks reports whether the document carries no kind besides checks.
func (d *ExportDocument) HasOnlyChecks() bool {
	return len(d.Channels) == 0 && len(d.MaintenanceWindows) == 0 && len(d.StatusPages) == 0 &&
		len(d.Groups) == 0
}

// IsEmpty reports whether every kind of the document is empty.
func (d *ExportDocument) IsEmpty() bool {
	return len(d.Checks) == 0 && d.HasOnlyChecks()
}
