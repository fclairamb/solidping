// Package coveragereport serves the monitoring coverage report (spec
// 2026-12-16-30) of an organization: which checks alert nobody, the gaps of
// the escalation policies, the members no policy reaches and the checks
// disabled during a period. Admin-only; reading it records nothing.
package coveragereport

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/handlers/evidencepack"
	"github.com/fclairamb/solidping/server/internal/httpx"
	"github.com/fclairamb/solidping/server/internal/monitoringcoverage"
)

// DefaultPeriod is the period covered when from and to are not given.
const DefaultPeriod = 90 * 24 * time.Hour

// ErrOrganizationNotFound is returned when the organization does not exist.
var ErrOrganizationNotFound = errors.New("organization not found")

// Sections that ?section= can select.
const (
	SectionChecks         = "checks"
	SectionPolicies       = "policies"
	SectionMembers        = "members"
	SectionDisabledChecks = "disabledChecks"
)

// Service builds the report of an organization.
type Service struct {
	db  db.Service
	now func() time.Time
}

// NewService creates the service.
func NewService(dbService db.Service) *Service {
	return &Service{db: dbService, now: time.Now}
}

// Report builds the report of the organization for the period.
func (s *Service) Report(
	ctx context.Context, orgSlug string, period monitoringcoverage.Period,
) (*monitoringcoverage.Report, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, ErrOrganizationNotFound
	}

	return monitoringcoverage.Build(ctx, s.db, org.UID, period, s.now())
}

// Handler provides the monitoring coverage endpoint.
type Handler struct {
	base.HandlerBase
	svc *Service
}

// NewHandler creates the handler.
func NewHandler(service *Service, cfg *config.Config) *Handler {
	return &Handler{HandlerBase: base.NewHandlerBase(cfg), svc: service}
}

// Get returns the report as JSON. from, to and timezone follow the evidence
// pack (366 days at most, to clamped to now) and default to the last 90 days.
// ?section= returns the period, the summary and that one list.
//
// Route: GET /api/v1/orgs/:org/monitoring-coverage (admin).
func (h *Handler) Get(writer http.ResponseWriter, req *http.Request) error {
	query := req.URL.Query()

	section := query.Get("section")
	switch section {
	case "", SectionChecks, SectionPolicies, SectionMembers, SectionDisabledChecks:
	default:
		return h.WriteError(writer, http.StatusBadRequest, base.ErrorCodeValidationError,
			"section must be checks, policies, members or disabledChecks")
	}

	now := h.svc.now()
	from, until := query.Get("from"), query.Get("to")

	if until == "" {
		until = now.UTC().Format(time.RFC3339)
	}

	if from == "" {
		end, err := time.Parse(time.RFC3339, until)
		if err != nil {
			end = now
		}

		from = end.Add(-DefaultPeriod).UTC().Format(time.RFC3339)
	}

	params, err := evidencepack.ParseParams(from, until, query.Get("timezone"), now)
	if err != nil {
		return h.WriteErrorErr(writer, req, http.StatusBadRequest, base.ErrorCodeValidationError, err.Error(), err)
	}

	report, err := h.svc.Report(req.Context(), httpx.Param(req, "org"),
		monitoringcoverage.Period{From: params.From, To: params.To})
	if err != nil {
		if errors.Is(err, ErrOrganizationNotFound) {
			return h.WriteError(writer, http.StatusNotFound, base.ErrorCodeOrganizationNotFound, "Organization not found")
		}

		return h.WriteInternalError(writer, req, err)
	}

	if section == "" {
		return h.WriteJSON(writer, http.StatusOK, report)
	}

	body := map[string]any{
		"period": report.Period, "generatedAt": report.GeneratedAt, "summary": report.Summary,
	}

	switch section {
	case SectionChecks:
		body[section] = report.Checks
	case SectionPolicies:
		body[section] = report.Policies
	case SectionMembers:
		body[section] = report.Members
	default:
		body[section] = report.DisabledChecks
	}

	return h.WriteJSON(writer, http.StatusOK, body)
}
