package evidencepack

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

const incidentPageSize = 200

// loadIncidents lists the incidents overlapping the period, oldest first:
// those that started before its end and were open or resolved after its start.
func (s *Service) loadIncidents(ctx context.Context, pack *Pack) ([]*models.Incident, error) {
	var (
		all       []*models.Incident
		cursorTS  *time.Time
		cursorUID *string
	)

	since, until := pack.Params.From, pack.Params.To

	for {
		page, _, err := s.db.ListIncidents(ctx, &models.ListIncidentsFilter{
			OrganizationUID: pack.Org.UID,
			ActiveSince:     &since,
			Until:           &until,
			Ascending:       true,
			CursorTimestamp: cursorTS,
			CursorUID:       cursorUID,
			Limit:           incidentPageSize + 1,
		})
		if err != nil {
			return nil, fmt.Errorf("list incidents: %w", err)
		}

		hasMore := len(page) > incidentPageSize
		if hasMore {
			page = page[:incidentPageSize]
		}

		all = append(all, page...)

		if !hasMore {
			return all, nil
		}

		last := page[len(page)-1]
		ts, uid := last.StartedAt, last.UID
		cursorTS, cursorUID = &ts, &uid
	}
}

// incidentsHeader is the column list of incidents.csv.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var incidentsHeader = []string{
	"uid", "number", "check_uid", "check", "severity", "state", "opened_at",
	"acknowledged_at", "acknowledged_by", "resolved_at", "resolved_by",
	"duration_seconds", "time_to_acknowledge_seconds", "time_to_resolve_seconds", "has_postmortem",
}

func hasPostmortem(incident *models.Incident) bool {
	return incident.Postmortem != nil && *incident.Postmortem != ""
}

func severityOf(incident *models.Incident) string {
	if value, ok := incident.Details["severity"].(string); ok {
		return value
	}

	return ""
}

func (s *Service) writeIncidentsCSV(
	ctx context.Context, archive *packWriter, dir *directory, incidents []*models.Incident,
) error {
	return archive.add(fileIncidentsCSV, func(out io.Writer) error {
		writer := csv.NewWriter(out)

		if err := writer.Write(incidentsHeader); err != nil {
			return err //nolint:wrapcheck // wrapped by add
		}

		for _, incident := range incidents {
			// Duration, time to acknowledge and time to resolve are the same
			// figures incidentinsights aggregates: from the opening instant.
			record := safeRecord([]string{
				incident.UID, strconv.FormatInt(incident.Number, 10),
				incident.CheckUID, dir.checkName(ctx, incident.CheckUID), severityOf(incident),
				stateName(incident), utc(&incident.StartedAt),
				utc(incident.AcknowledgedAt), dir.user(ctx, incident.AcknowledgedBy),
				utc(incident.ResolvedAt), dir.user(ctx, incident.ResolvedBy),
				seconds(incident.StartedAt, incident.ResolvedAt),
				seconds(incident.StartedAt, incident.AcknowledgedAt),
				seconds(incident.StartedAt, incident.ResolvedAt),
				strconv.FormatBool(hasPostmortem(incident)),
			})

			if err := writer.Write(record); err != nil {
				return err //nolint:wrapcheck // wrapped by add
			}
		}

		writer.Flush()

		return writer.Error() //nolint:wrapcheck // wrapped by add
	})
}

func (s *Service) writePostmortems(
	ctx context.Context, archive *packWriter, dir *directory, incidents []*models.Incident,
) error {
	for _, incident := range incidents {
		if !hasPostmortem(incident) {
			continue
		}

		header := fmt.Sprintf("# Post-mortem: %s\n\n- Incident: %s (#%d)\n- Check: %s\n- Opened: %s\n- Resolved: %s\n"+
			"- Last edited by: %s\n- Last edited at: %s\n\n---\n\n",
			incidentTitle(incident), incident.UID, incident.Number, dir.checkName(ctx, incident.CheckUID),
			utc(&incident.StartedAt), orDash(utc(incident.ResolvedAt)),
			orDash(dir.user(ctx, incident.PostmortemUpdatedBy)), orDash(utc(incident.PostmortemUpdatedAt)))

		content := []byte(header + *incident.Postmortem + "\n")

		if err := archive.addBytes(filePostmortems+incident.UID+".md", content); err != nil {
			return err
		}
	}

	return nil
}

func incidentTitle(incident *models.Incident) string {
	if incident.Title != nil && *incident.Title != "" {
		return *incident.Title
	}

	return fmt.Sprintf("Incident #%d", incident.Number)
}

func orDash(value string) string {
	if value == "" {
		return "-"
	}

	return value
}

// stateName is the incident state as the API spells it.
func stateName(incident *models.Incident) string {
	if incident.State == models.IncidentStateResolved {
		return "resolved"
	}

	return "active"
}
