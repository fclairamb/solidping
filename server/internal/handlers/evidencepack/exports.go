package evidencepack

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strconv"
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
	checks, err := s.listChecks(ctx, pack.Org.UID)
	if err != nil {
		return err
	}

	from, until := pack.Params.From, pack.Params.To

	var versions []*models.CheckVersion

	for _, check := range checks {
		all, listErr := s.db.ListCheckVersions(ctx, check.UID, 0)
		if listErr != nil {
			return fmt.Errorf("list versions of check %s: %w", check.UID, listErr)
		}

		for _, version := range all {
			if !version.CreatedAt.Before(from) && version.CreatedAt.Before(until) {
				versions = append(versions, version)
			}
		}
	}

	sort.SliceStable(versions, func(i, j int) bool { return versions[i].CreatedAt.Before(versions[j].CreatedAt) })

	windows, err := s.windowsOverlapping(ctx, pack)
	if err != nil {
		return err
	}

	return archive.add(fileChanges, func(out io.Writer) error {
		writer := csv.NewWriter(out)

		if err = writer.Write(changesHeader); err != nil {
			return err //nolint:wrapcheck // wrapped by add
		}

		for _, version := range versions {
			created := version.CreatedAt
			record := safeRecord([]string{
				kindCheckVersion, utc(&created), "", version.CheckUID, dir.checkName(ctx, version.CheckUID),
				strconv.Itoa(version.Version), string(version.Origin), string(version.Status),
				dir.user(ctx, version.ActorUserUID), "", derefString(version.Reason),
			})

			if err = writer.Write(record); err != nil {
				return err //nolint:wrapcheck // wrapped by add
			}
		}

		for _, window := range windows {
			start, end := window.StartAt, window.EndAt
			record := safeRecord([]string{
				kindMaintenanceWindow, utc(&start), utc(&end), "", "", "", "", "",
				dir.user(ctx, window.CreatedBy), s.windowScope(ctx, dir, window), window.Title,
			})

			if err = writer.Write(record); err != nil {
				return err //nolint:wrapcheck // wrapped by add
			}
		}

		writer.Flush()

		return writer.Error() //nolint:wrapcheck // wrapped by add
	})
}

// windowsOverlapping lists the maintenance windows touching the period. A
// recurring window counts from its first occurrence until its recurrence end.
func (s *Service) windowsOverlapping(ctx context.Context, pack *Pack) ([]*models.MaintenanceWindow, error) {
	all, err := s.db.ListMaintenanceWindows(ctx, pack.Org.UID, models.ListMaintenanceWindowsFilter{})
	if err != nil {
		return nil, fmt.Errorf("list maintenance windows: %w", err)
	}

	from, until := pack.Params.From, pack.Params.To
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
	checks, err := s.listChecks(ctx, dir.orgUID)
	if err != nil {
		return err
	}

	return archive.add(fileInventory, func(out io.Writer) error {
		writer := csv.NewWriter(out)

		if err = writer.Write(inventoryHeader); err != nil {
			return err //nolint:wrapcheck // wrapped by add
		}

		for _, check := range checks {
			record, recErr := s.inventoryRecord(ctx, dir, check)
			if recErr != nil {
				return recErr
			}

			if err = writer.Write(safeRecord(record)); err != nil {
				return err //nolint:wrapcheck // wrapped by add
			}
		}

		writer.Flush()

		return writer.Error() //nolint:wrapcheck // wrapped by add
	})
}

func (s *Service) inventoryRecord(ctx context.Context, dir *directory, check *models.Check) ([]string, error) {
	labels, err := s.db.GetLabelsForCheck(ctx, check.UID)
	if err != nil {
		return nil, fmt.Errorf("labels of check %s: %w", check.UID, err)
	}

	labelPairs := make([]string, 0, len(labels))
	for _, label := range labels {
		labelPairs = append(labelPairs, label.Key+":"+label.Value)
	}

	sort.Strings(labelPairs)

	connections, err := s.db.ListCheckConnectionsWithSettings(ctx, check.UID)
	if err != nil {
		return nil, fmt.Errorf("channels of check %s: %w", check.UID, err)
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

	regions := append([]string(nil), check.Regions...)
	sort.Strings(regions)

	return []string{
		check.UID, displayName(check), check.Type, targetOf(check.Config),
		time.Duration(check.Period).String(), joinSorted(regions), joinSorted(labelPairs),
		strconv.FormatBool(check.Enabled), policy, joinSorted(channels),
	}, nil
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
