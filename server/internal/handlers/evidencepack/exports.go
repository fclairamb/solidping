package evidencepack

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/accessreview"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
)

// writeAuditLog writes the CSV of the audit log export (spec 2026-12-13-12 of
// the audit log), same columns, same redaction, same bytes. The export event
// itself is left out: the pack records its own.
func (s *Service) writeAuditLog(ctx context.Context, archive *packWriter, pack *Pack) error {
	from, until := pack.Params.From, pack.Params.To

	var rows *events.CSVWriter

	err := s.events.ExportEvents(ctx, pack.Org.Slug, &events.ExportOptions{
		Filters: events.ListEventsOptions{
			Since:  &from,
			Until:  &until,
			Caller: events.Caller{UserUID: pack.User.UID, SuperAdmin: pack.User.SuperAdmin},
		},
		Format:    events.FormatCSV,
		SkipAudit: true,
	}, func() error {
		out, err := archive.open(fileAuditLog)
		if err != nil {
			return err
		}

		rows, err = events.NewCSVWriter(out)

		return err //nolint:wrapcheck // wrapped below
	}, func(batch []events.EventResponse) error {
		return rows.Write(batch) //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return fmt.Errorf("export audit log: %w", err)
	}

	return archive.closeEntry()
}

// changesHeader is the column list of changes.csv.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var changesHeader = []string{
	"kind", "time", "end", "check_uid", "check", "version", "origin", "status", "actor", "scope", "title",
}

const (
	kindCheckVersion      = "check_version"
	kindMaintenanceWindow = "maintenance_window"
)

// writeChanges writes the check versions created in the period, then the
// maintenance windows overlapping it.
func (s *Service) writeChanges(ctx context.Context, archive *packWriter, dir *directory, pack *Pack) error {
	rows, err := s.changeRows(ctx, dir, pack.Params)
	if err != nil {
		return err
	}

	return archive.add(fileChanges, func(out io.Writer) error {
		return writeCSV(out, changesHeader, len(rows), func(i int) []string { return rows[i].record() })
	})
}

// windowsOverlapping lists the maintenance windows touching the period. A
// recurring window counts from its first occurrence until its recurrence end.
func (s *Service) windowsOverlapping(
	ctx context.Context, orgUID string, params *Params,
) ([]*models.MaintenanceWindow, error) {
	all, err := s.db.ListMaintenanceWindows(ctx, orgUID, models.ListMaintenanceWindowsFilter{})
	if err != nil {
		return nil, fmt.Errorf("list maintenance windows: %w", err)
	}

	from, until := params.From, params.To
	out := make([]*models.MaintenanceWindow, 0, len(all))

	for _, window := range all {
		end := window.EndAt
		if window.Recurrence != "" && window.Recurrence != models.RecurrenceNone {
			end = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
			if window.RecurrenceEnd != nil {
				end = *window.RecurrenceEnd
			}
		}

		if window.StartAt.Before(until) && end.After(from) {
			out = append(out, window)
		}
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].StartAt.Before(out[j].StartAt) })

	return out, nil
}

// windowScope names what a maintenance window covers.
func (s *Service) windowScope(ctx context.Context, dir *directory, window *models.MaintenanceWindow) string {
	links, err := s.db.ListMaintenanceWindowChecks(ctx, window.UID)
	if err != nil || len(links) == 0 {
		return "organization"
	}

	scope := make([]string, 0, len(links))

	for _, link := range links {
		switch {
		case link.CheckUID != nil:
			scope = append(scope, "check:"+dir.checkName(ctx, *link.CheckUID))
		case link.CheckGroupUID != nil:
			scope = append(scope, "group:"+dir.groupName(ctx, *link.CheckGroupUID))
		}
	}

	sort.Strings(scope)

	return joinSorted(scope)
}

func (s *Service) listChecks(ctx context.Context, orgUID string) ([]*models.Check, error) {
	internal := "false"

	checks, _, err := s.db.ListChecks(ctx, orgUID, &models.ListChecksFilter{Internal: &internal})
	if err != nil {
		return nil, fmt.Errorf("list checks: %w", err)
	}

	sort.SliceStable(checks, func(i, j int) bool {
		left, right := strings.ToLower(displayName(checks[i])), strings.ToLower(displayName(checks[j]))
		if left != right {
			return left < right
		}

		return checks[i].UID < checks[j].UID
	})

	return checks, nil
}

// inventoryHeader is the column list of inventory.csv.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var inventoryHeader = []string{
	"uid", "name", "type", "target", "interval", "regions", "labels", "enabled",
	"escalation_policy", "channels",
}

// writeInventory writes the checks as they are now. The config is never read
// beyond the target, which is sanitized.
func (s *Service) writeInventory(ctx context.Context, archive *packWriter, dir *directory) error {
	rows, err := s.inventoryRows(ctx, dir)
	if err != nil {
		return err
	}

	return archive.add(fileInventory, func(out io.Writer) error {
		return writeCSV(out, inventoryHeader, len(rows), func(i int) []string { return rows[i].record() })
	})
}

// writeCSV writes a header then count records.
func writeCSV(out io.Writer, header []string, count int, record func(int) []string) error {
	writer := csv.NewWriter(out)

	if err := writer.Write(header); err != nil {
		return err //nolint:wrapcheck // wrapped by add
	}

	for i := range count {
		if err := writer.Write(record(i)); err != nil {
			return err //nolint:wrapcheck // wrapped by add
		}
	}

	writer.Flush()

	return writer.Error() //nolint:wrapcheck // wrapped by add
}

// writeAccessReview writes the access review as it is now, with the latest
// completed review on every line.
func (s *Service) writeAccessReview(ctx context.Context, archive *packWriter, pack *Pack) error {
	report, err := s.access.Report(ctx, pack.Org.Slug)
	if err != nil {
		return fmt.Errorf("access review: %w", err)
	}

	return archive.add(fileAccessReview, func(out io.Writer) error {
		return accessreview.WriteCSVWithReview(out, report.Data, report.LastReview)
	})
}
