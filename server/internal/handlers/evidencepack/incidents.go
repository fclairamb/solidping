package evidencepack

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

const incidentPageSize = 200

// loadIncidents lists the incidents overlapping the period, oldest first:
// those that started before its end and were open or resolved after its start.
func (s *Service) loadIncidents(ctx context.Context, orgUID string, params *Params) ([]*models.Incident, error) {
	var (
		all       []*models.Incident
		cursorTS  *time.Time
		cursorUID *string
	)

	since, until := params.From, params.To

	for {
		page, _, err := s.db.ListIncidents(ctx, &models.ListIncidentsFilter{
			OrganizationUID: orgUID,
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
	rows := incidentRows(ctx, dir, incidents)

	return archive.add(fileIncidentsCSV, func(out io.Writer) error {
		return writeCSV(out, incidentsHeader, len(rows), func(i int) []string { return rows[i].record() })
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
