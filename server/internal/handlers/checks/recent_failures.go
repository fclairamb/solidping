package checks

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/failurereason"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/systemconfig"
	"github.com/fclairamb/solidping/server/internal/uptimebar"
)

// Bounds of GET /checks/recent-failures (spec 2026-12-24-01).
const (
	recentFailuresDefaultLimit = 10
	recentFailuresMaxLimit     = 50
	recentFailuresPerCheck     = 5
	recentFailuresWindowHours  = 24
)

// RecentFailuresResponse is the body of GET /checks/recent-failures.
type RecentFailuresResponse struct {
	Data []RecentFailuresCheck `json:"data"`
	// Total is the number of checks with a failed run, before the limit.
	Total  int                  `json:"total"`
	Window RecentFailuresWindow `json:"window"`
}

// RecentFailuresWindow is the period the failed runs were searched in.
type RecentFailuresWindow struct {
	PeriodStartAfter time.Time `json:"periodStartAfter"`
	Hours            int       `json:"hours"`
}

// RecentFailuresCheck is one check with its failed runs.
type RecentFailuresCheck struct {
	CheckUID     string `json:"checkUid"`
	CheckName    string `json:"checkName"`
	CheckSlug    string `json:"checkSlug"`
	CheckType    string `json:"checkType"`
	CheckStatus  string `json:"checkStatus"`
	CheckEnabled bool   `json:"checkEnabled"`
	FailureCount int    `json:"failureCount"`
	// Incident is the most recent incident of the check open at some point in
	// the window, null for a failure that opened none.
	Incident *RecentFailuresIncident `json:"incident"`
	// Failures are the newest failed runs, newest first.
	Failures []RecentFailuresRun `json:"failures"`
}

// RecentFailuresIncident identifies an incident.
type RecentFailuresIncident struct {
	UID    string `json:"uid"`
	Number int64  `json:"number"`
	State  string `json:"state"`
}

// RecentFailuresRun is one failed run.
type RecentFailuresRun struct {
	UID           string    `json:"uid"`
	PeriodStart   time.Time `json:"periodStart"`
	Status        string    `json:"status"`
	FailureReason string    `json:"failureReason,omitempty"`
	Region        *string   `json:"region,omitempty"`
	DurationMs    *float32  `json:"durationMs,omitempty"`
}

// GetRecentFailures handles GET /api/v1/orgs/{org}/checks/recent-failures: one
// row per check with a failed run in the last 24 hours, narrowed by the list
// filters. It MUST stay registered ahead of GET /orgs/:org/checks/:checkUid.
func (h *Handler) GetRecentFailures(writer http.ResponseWriter, req *http.Request) error {
	query := req.URL.Query()

	filter, err := ParseCheckFilter(query)
	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	limit, err := base.ParsePageLimit(query, recentFailuresDefaultLimit, recentFailuresMaxLimit)
	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	response, err := h.svc.ListRecentFailures(req.Context(), h.cfg, httpx.Param(req, "org"), &filter, limit)
	if err != nil {
		return h.handleListError(writer, req, err)
	}

	return h.WriteJSON(writer, http.StatusOK, response)
}

// ListRecentFailures returns the checks matching filter that had a failed run
// lately. The window is 24 hours, or the raw results retention when shorter.
// The organization's availability policy decides whether runs recorded during
// a maintenance window count. Samples that never worked are left out, as in
// the stats.
func (s *Service) ListRecentFailures(
	ctx context.Context, cfg *config.Config, orgSlug string, filter *CheckFilter, limit int,
) (RecentFailuresResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		return RecentFailuresResponse{}, ErrOrganizationNotFound
	}

	policy, err := uptimebar.OrgPolicy(ctx, s.db, org.UID)
	if err != nil {
		return RecentFailuresResponse{}, err
	}

	samples, err := s.db.ListNeverWorkedSampleUIDs(ctx, org.UID)
	if err != nil {
		return RecentFailuresResponse{}, err
	}

	rawHours, _ := systemconfig.ResolveReadSideRetention(ctx, s.db, cfg)
	hours := min(recentFailuresWindowHours, rawHours)
	since := s.now().UTC().Add(-time.Duration(hours) * time.Hour)

	listFilter := filter.listFilter()
	listFilter.ExcludeUIDs = samples

	rows, total, err := s.db.ListRecentFailures(ctx, org.UID, listFilter, &models.RecentFailuresOptions{
		Since:              since,
		ExcludeMaintenance: policy.ExcludeMaintenance,
		Limit:              limit,
		PerCheck:           recentFailuresPerCheck,
	})
	if err != nil {
		return RecentFailuresResponse{}, err
	}

	data, err := s.recentFailuresRows(ctx, org.UID, rows, since)
	if err != nil {
		return RecentFailuresResponse{}, err
	}

	return RecentFailuresResponse{
		Data:   data,
		Total:  total,
		Window: RecentFailuresWindow{PeriodStartAfter: since, Hours: hours},
	}, nil
}

// recentFailuresRows adds the checks and their incidents to the failed runs,
// with one query for each whatever the number of rows.
func (s *Service) recentFailuresRows(
	ctx context.Context, orgUID string, rows []models.CheckRecentFailures, since time.Time,
) ([]RecentFailuresCheck, error) {
	out := make([]RecentFailuresCheck, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}

	checkUIDs := make([]string, len(rows))
	for i := range rows {
		checkUIDs[i] = rows[i].CheckUID
	}

	checksByUID, err := s.db.GetChecksByUIDs(ctx, orgUID, checkUIDs)
	if err != nil {
		return nil, err
	}

	incidents, _, err := s.db.ListIncidents(ctx, &models.ListIncidentsFilter{
		OrganizationUID: orgUID,
		CheckUIDs:       checkUIDs,
		Kinds:           []string{models.IncidentKindCheck},
		ActiveSince:     &since,
	})
	if err != nil {
		return nil, fmt.Errorf("list incidents of recent failures: %w", err)
	}

	// The list is newest first: the first one seen for a check is its latest.
	incidentByCheck := make(map[string]*RecentFailuresIncident, len(rows))

	for _, incident := range incidents {
		if incidentByCheck[incident.CheckUID] != nil {
			continue
		}

		state := "resolved"
		if incident.State == models.IncidentStateActive {
			state = "active"
		}

		incidentByCheck[incident.CheckUID] = &RecentFailuresIncident{
			UID: incident.UID, Number: incident.Number, State: state,
		}
	}

	for i := range rows {
		// A check deleted between the two queries has nothing to show.
		check, ok := checksByUID[rows[i].CheckUID]
		if !ok {
			continue
		}

		row := RecentFailuresCheck{
			CheckUID:     check.UID,
			CheckType:    check.Type,
			CheckStatus:  check.Status.String(),
			CheckEnabled: check.Enabled,
			FailureCount: rows[i].FailureCount,
			Incident:     incidentByCheck[check.UID],
			Failures:     recentFailureRuns(rows[i].Failures),
		}

		if check.Name != nil {
			row.CheckName = *check.Name
		}

		if check.Slug != nil {
			row.CheckSlug = *check.Slug
		}

		out = append(out, row)
	}

	return out, nil
}

// recentFailureRuns renders the failed runs, with the failure reason the check
// page shows.
func recentFailureRuns(results []*models.Result) []RecentFailuresRun {
	out := make([]RecentFailuresRun, 0, len(results))

	for _, result := range results {
		run := RecentFailuresRun{
			UID:         result.UID,
			PeriodStart: result.PeriodStart,
			Region:      result.Region,
			DurationMs:  result.Duration,
		}

		if result.Status != nil {
			run.Status = strings.ToLower(models.StatusToString(*result.Status))
		}

		run.FailureReason, _ = failurereason.ForResult(result)
		out = append(out, run)
	}

	return out
}
