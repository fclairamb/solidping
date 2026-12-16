package evidencepack

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// One builder, two writers (spec 2026-12-16-33): inventory.csv, incidents.csv
// and changes.csv of the pack and the JSON of the evidence API are written
// from the same typed rows, so the two cannot drift.

// Label is one key and value of a check.
type Label struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// InventoryRow is one check of inventory.csv, as it is now. It carries the
// sanitized target, never the configuration.
type InventoryRow struct {
	UID              string   `json:"uid"`
	Name             string   `json:"name"`
	Type             string   `json:"type"`
	Target           string   `json:"target"`
	IntervalSeconds  int64    `json:"intervalSeconds"`
	Regions          []string `json:"regions"`
	Labels           []Label  `json:"labels"`
	Enabled          bool     `json:"enabled"`
	EscalationPolicy string   `json:"escalationPolicy"`
	Channels         []string `json:"channels"`
	// Routing and PolicySource are the effective routing of the check, from
	// the monitoring coverage (spec 2026-12-16-30). The API only: the CSV
	// keeps its columns, coverage.csv carries the routing in the pack.
	Routing      string `json:"routing,omitempty"`
	PolicySource string `json:"policySource,omitempty"`

	interval time.Duration
}

func (r *InventoryRow) record() []string {
	labels := make([]string, 0, len(r.Labels))
	for i := range r.Labels {
		labels = append(labels, r.Labels[i].Key+":"+r.Labels[i].Value)
	}

	return safeRecord([]string{
		r.UID, r.Name, r.Type, r.Target, r.interval.String(), joinSorted(r.Regions), joinSorted(labels),
		strconv.FormatBool(r.Enabled), r.EscalationPolicy, joinSorted(r.Channels),
	})
}

// inventoryRows lists the checks as they are now, sorted by name.
func (s *Service) inventoryRows(ctx context.Context, dir *directory) ([]InventoryRow, error) {
	checks, err := s.listChecks(ctx, dir.orgUID)
	if err != nil {
		return nil, err
	}

	rows := make([]InventoryRow, 0, len(checks))

	for _, check := range checks {
		row, rowErr := s.inventoryRow(ctx, dir, check)
		if rowErr != nil {
			return nil, rowErr
		}

		rows = append(rows, row)
	}

	return rows, nil
}

func (s *Service) inventoryRow(ctx context.Context, dir *directory, check *models.Check) (InventoryRow, error) {
	labels, err := s.db.GetLabelsForCheck(ctx, check.UID)
	if err != nil {
		return InventoryRow{}, fmt.Errorf("labels of check %s: %w", check.UID, err)
	}

	labelRows := make([]Label, 0, len(labels))
	for _, label := range labels {
		labelRows = append(labelRows, Label{Key: label.Key, Value: label.Value})
	}

	sort.Slice(labelRows, func(i, j int) bool {
		return labelRows[i].Key+":"+labelRows[i].Value < labelRows[j].Key+":"+labelRows[j].Value
	})

	connections, err := s.db.ListCheckConnectionsWithSettings(ctx, check.UID)
	if err != nil {
		return InventoryRow{}, fmt.Errorf("channels of check %s: %w", check.UID, err)
	}

	channels := make([]string, 0, len(connections))
	for _, connection := range connections {
		channels = append(channels, dir.channelName(ctx, connection.ConnectionUID))
	}

	sort.Strings(channels)

	policy := ""
	if check.EscalationPolicyUID != nil && *check.EscalationPolicyUID != "" {
		policy = dir.policyName(ctx, *check.EscalationPolicyUID)
	}

	regions := append([]string{}, check.Regions...)
	sort.Strings(regions)

	interval := time.Duration(check.Period)

	return InventoryRow{
		UID: check.UID, Name: displayName(check), Type: check.Type, Target: targetOf(check.Config),
		IntervalSeconds: int64(interval.Seconds()), Regions: regions, Labels: labelRows,
		Enabled: check.Enabled, EscalationPolicy: policy, Channels: channels, interval: interval,
	}, nil
}

// IncidentRow is one incident of incidents.csv. Durations are from the
// opening instant, the figures incidentinsights aggregates.
type IncidentRow struct {
	UID                      string     `json:"uid"`
	Number                   int64      `json:"number"`
	CheckUID                 string     `json:"checkUid"`
	Check                    string     `json:"check"`
	Severity                 string     `json:"severity"`
	State                    string     `json:"state"`
	OpenedAt                 time.Time  `json:"openedAt"`
	AcknowledgedAt           *time.Time `json:"acknowledgedAt"`
	AcknowledgedBy           string     `json:"acknowledgedBy"`
	ResolvedAt               *time.Time `json:"resolvedAt"`
	ResolvedBy               string     `json:"resolvedBy"`
	DurationSeconds          *int64     `json:"durationSeconds"`
	TimeToAcknowledgeSeconds *int64     `json:"timeToAcknowledgeSeconds"`
	TimeToResolveSeconds     *int64     `json:"timeToResolveSeconds"`
	HasPostmortem            bool       `json:"hasPostmortem"`
}

func (r *IncidentRow) record() []string {
	return safeRecord([]string{
		r.UID, strconv.FormatInt(r.Number, 10), r.CheckUID, r.Check, r.Severity, r.State, utc(&r.OpenedAt),
		utc(r.AcknowledgedAt), r.AcknowledgedBy, utc(r.ResolvedAt), r.ResolvedBy,
		formatSeconds(r.DurationSeconds), formatSeconds(r.TimeToAcknowledgeSeconds),
		formatSeconds(r.TimeToResolveSeconds), strconv.FormatBool(r.HasPostmortem),
	})
}

func incidentRows(ctx context.Context, dir *directory, incidents []*models.Incident) []IncidentRow {
	rows := make([]IncidentRow, 0, len(incidents))

	for _, incident := range incidents {
		rows = append(rows, IncidentRow{
			UID: incident.UID, Number: incident.Number,
			CheckUID: incident.CheckUID, Check: dir.checkName(ctx, incident.CheckUID),
			Severity: severityOf(incident), State: stateName(incident),
			OpenedAt:       instant(incident.StartedAt),
			AcknowledgedAt: instantPtr(incident.AcknowledgedAt), AcknowledgedBy: dir.user(ctx, incident.AcknowledgedBy),
			ResolvedAt: instantPtr(incident.ResolvedAt), ResolvedBy: dir.user(ctx, incident.ResolvedBy),
			DurationSeconds:          secondsBetween(incident.StartedAt, incident.ResolvedAt),
			TimeToAcknowledgeSeconds: secondsBetween(incident.StartedAt, incident.AcknowledgedAt),
			TimeToResolveSeconds:     secondsBetween(incident.StartedAt, incident.ResolvedAt),
			HasPostmortem:            hasPostmortem(incident),
		})
	}

	return rows
}

// ChangeRow is one line of changes.csv: a check version created in the
// period, or a maintenance window overlapping it.
type ChangeRow struct {
	Kind     string     `json:"kind"`
	Time     time.Time  `json:"time"`
	End      *time.Time `json:"end"`
	CheckUID string     `json:"checkUid"`
	Check    string     `json:"check"`
	Version  *int       `json:"version"`
	Origin   string     `json:"origin"`
	Status   string     `json:"status"`
	Actor    string     `json:"actor"`
	Scope    string     `json:"scope"`
	Title    string     `json:"title"`
}

func (r *ChangeRow) record() []string {
	version := ""
	if r.Version != nil {
		version = strconv.Itoa(*r.Version)
	}

	return safeRecord([]string{
		r.Kind, utc(&r.Time), utc(r.End), r.CheckUID, r.Check, version, r.Origin, r.Status, r.Actor, r.Scope, r.Title,
	})
}

// changeRows lists the check versions created in the period, then the
// maintenance windows overlapping it.
func (s *Service) changeRows(ctx context.Context, dir *directory, params *Params) ([]ChangeRow, error) {
	checks, err := s.listChecks(ctx, dir.orgUID)
	if err != nil {
		return nil, err
	}

	from, until := params.From, params.To

	var versions []*models.CheckVersion

	for _, check := range checks {
		all, listErr := s.db.ListCheckVersions(ctx, check.UID, 0)
		if listErr != nil {
			return nil, fmt.Errorf("list versions of check %s: %w", check.UID, listErr)
		}

		for _, version := range all {
			if !version.CreatedAt.Before(from) && version.CreatedAt.Before(until) {
				versions = append(versions, version)
			}
		}
	}

	sort.SliceStable(versions, func(i, j int) bool { return versions[i].CreatedAt.Before(versions[j].CreatedAt) })

	windows, err := s.windowsOverlapping(ctx, dir.orgUID, params)
	if err != nil {
		return nil, err
	}

	rows := make([]ChangeRow, 0, len(versions)+len(windows))

	for _, version := range versions {
		number := version.Version
		rows = append(rows, ChangeRow{
			Kind: kindCheckVersion, Time: instant(version.CreatedAt), CheckUID: version.CheckUID,
			Check: dir.checkName(ctx, version.CheckUID), Version: &number, Origin: string(version.Origin),
			Status: string(version.Status), Actor: dir.user(ctx, version.ActorUserUID), Title: derefString(version.Reason),
		})
	}

	for _, window := range windows {
		rows = append(rows, ChangeRow{
			Kind: kindMaintenanceWindow, Time: instant(window.StartAt), End: instantPtr(&window.EndAt),
			Actor: dir.user(ctx, window.CreatedBy), Scope: s.windowScope(ctx, dir, window), Title: window.Title,
		})
	}

	return rows, nil
}

// instant is a timestamp as the evidence writes it: UTC, to the second.
func instant(value time.Time) time.Time {
	return value.UTC().Truncate(time.Second)
}

func instantPtr(value *time.Time) *time.Time {
	if value == nil || value.IsZero() {
		return nil
	}

	out := instant(*value)

	return &out
}

func secondsBetween(from time.Time, to *time.Time) *int64 {
	if to == nil {
		return nil
	}

	value := int64(to.Sub(from).Seconds())

	return &value
}

func formatSeconds(value *int64) string {
	if value == nil {
		return ""
	}

	return strconv.FormatInt(*value, 10)
}
