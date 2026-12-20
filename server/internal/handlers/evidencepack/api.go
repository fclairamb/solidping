package evidencepack

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/auth"
	"github.com/fclairamb/solidping/server/internal/incidentinsights"
	"github.com/fclairamb/solidping/server/internal/monitoringcoverage"
	"github.com/fclairamb/solidping/server/internal/slo"
	"github.com/fclairamb/solidping/server/internal/version"
)

// The evidence API (spec 2026-12-16-33): the evidence pack, file by file, as
// JSON. Same rows and same redaction as the zip; reading records nothing.

// ErrInvalidCursor is returned when an incidents cursor names no incident of
// the period.
var ErrInvalidCursor = errors.New("invalid cursor")

// APIPeriod is the period of a response.
type APIPeriod struct {
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
	Timezone string    `json:"timezone"`
}

func periodOf(params *Params) *APIPeriod {
	return &APIPeriod{From: instant(params.From), To: instant(params.To), Timezone: params.Timezone}
}

// IndexResource is one resource the index points to.
type IndexResource struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description"`
}

// IndexRetention is the audit retention of the organization now.
type IndexRetention struct {
	Days        int        `json:"days"`
	Source      string     `json:"source"`
	KeptForever bool       `json:"keptForever"`
	Horizon     *time.Time `json:"horizon"`
}

// IndexOrganization names the organization.
type IndexOrganization struct {
	UID  string `json:"uid"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// IndexResponse is GET /evidence.
type IndexResponse struct {
	Organization     IndexOrganization `json:"organization"`
	Resources        []IndexResource   `json:"resources"`
	AuditRetention   IndexRetention    `json:"auditRetention"`
	SolidpingVersion string            `json:"solidpingVersion"`
	GeneratedAt      time.Time         `json:"generatedAt"`
}

// InventoryResponse is GET /evidence/inventory.
type InventoryResponse struct {
	Data        []InventoryRow `json:"data"`
	GeneratedAt time.Time      `json:"generatedAt"`
}

// IncidentsPagination is the cursor of the next page, absent on the last one.
type IncidentsPagination struct {
	Cursor string `json:"cursor,omitempty"`
	Size   int    `json:"size"`
}

// IncidentsResponse is GET /evidence/incidents. The summary covers the whole
// period, whatever the page.
type IncidentsResponse struct {
	Data        []IncidentRow            `json:"data"`
	Summary     incidentinsights.Summary `json:"summary"`
	Pagination  IncidentsPagination      `json:"pagination"`
	Period      *APIPeriod               `json:"period"`
	GeneratedAt time.Time                `json:"generatedAt"`
}

// ChangesResponse is GET /evidence/changes.
type ChangesResponse struct {
	Data        []ChangeRow `json:"data"`
	Period      *APIPeriod  `json:"period"`
	GeneratedAt time.Time   `json:"generatedAt"`
}

// AvailabilityCheck is one check of the availability table.
type AvailabilityCheck struct {
	UID                 string   `json:"uid"`
	Name                string   `json:"name"`
	HasData             bool     `json:"hasData"`
	AvailabilityPercent *float64 `json:"availabilityPercent"`
	DownAllPeriod       bool     `json:"downAllPeriod"`
}

// AvailabilitySLO is one objective of the SLO table.
type AvailabilitySLO struct {
	UID                    string   `json:"uid"`
	Name                   string   `json:"name"`
	HasData                bool     `json:"hasData"`
	AttainmentPercent      *float64 `json:"attainmentPercent"`
	TargetPercent          float64  `json:"targetPercent"`
	State                  string   `json:"state"`
	BudgetRemainingSeconds int64    `json:"budgetRemainingSeconds"`
}

// AvailabilityResponse is GET /evidence/availability: the per-check table and
// the SLO table of availability.html.
type AvailabilityResponse struct {
	Data        []AvailabilityCheck `json:"data"`
	SLOs        []AvailabilitySLO   `json:"slos"`
	Period      *APIPeriod          `json:"period"`
	GeneratedAt time.Time           `json:"generatedAt"`
}

// EvidenceToken is one evidence token of the organization, metadata only.
type EvidenceToken struct {
	UID        string     `json:"uid"`
	Name       string     `json:"name"`
	OwnerUID   string     `json:"ownerUid"`
	OwnerEmail string     `json:"ownerEmail"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
	ExpiresAt  *time.Time `json:"expiresAt"`
}

// EvidenceTokensResponse is GET /evidence/tokens.
type EvidenceTokensResponse struct {
	Data []EvidenceToken `json:"data"`
}

func (s *Service) organization(ctx context.Context, orgSlug string) (*models.Organization, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, ErrOrganizationNotFound
	}

	return org, nil
}

// evidenceResources are the resources of the index, relative to the org.
//
//nolint:gochecknoglobals // Effectively a constant table; Go has no const slices.
var evidenceResources = []IndexResource{
	{Name: "inventory", URL: "/evidence/inventory", Description: "Checks with their sanitized target and routing"},
	{Name: "incidents", URL: "/evidence/incidents", Description: "Incidents with acknowledge and resolve times"},
	{Name: "changes", URL: "/evidence/changes", Description: "Check versions and maintenance windows"},
	{Name: "availability", URL: "/evidence/availability", Description: "Availability per check and SLO attainment"},
	{Name: "accessReview", URL: "/access-review", Description: "Members, roles, sign-in methods, 2FA and tokens"},
	{Name: "auditLog", URL: "/events", Description: "The audit log, cursor-paginated"},
	{Name: "auditLogExport", URL: "/events/export", Description: "The audit log as CSV or NDJSON"},
	{Name: "monitoringCoverage", URL: "/monitoring-coverage", Description: "Which checks alert somebody"},
	{Name: "evidencePack", URL: "/evidence-pack", Description: "Every file above in one zip"},
}

// Index describes the evidence API of an organization.
func (s *Service) Index(ctx context.Context, orgSlug string) (*IndexResponse, error) {
	org, err := s.organization(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()
	base := "/api/v1/orgs/" + org.Slug

	if s.cfg != nil && s.cfg.Server.BaseURL != "" {
		base = strings.TrimRight(s.cfg.Server.BaseURL, "/") + base
	}

	resources := make([]IndexResource, 0, len(evidenceResources))
	for i := range evidenceResources {
		resource := evidenceResources[i]
		resource.URL = base + resource.URL
		resources = append(resources, resource)
	}

	retention := audit.EffectiveRetention(ctx, s.db, s.cfg, org.UID)
	out := &IndexResponse{
		Organization: IndexOrganization{UID: org.UID, Slug: org.Slug, Name: org.Name},
		Resources:    resources,
		AuditRetention: IndexRetention{
			Days: retention.Days, Source: retention.Source, KeptForever: retention.KeptForever(),
		},
		SolidpingVersion: version.Get().Version,
		GeneratedAt:      instant(now),
	}

	if horizon, ok := retention.Horizon(now); ok {
		out.AuditRetention.Horizon = instantPtr(&horizon)
	}

	return out, nil
}

// Inventory lists the checks as they are now, with their effective routing.
func (s *Service) Inventory(ctx context.Context, orgSlug string) (*InventoryResponse, error) {
	org, err := s.organization(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()

	rows, err := s.inventoryRows(ctx, newDirectory(s.db, org.UID))
	if err != nil {
		return nil, err
	}

	coverage, err := monitoringcoverage.Build(ctx, s.db, org.UID, monitoringcoverage.Period{From: now, To: now}, now)
	if err != nil {
		return nil, fmt.Errorf("build monitoring coverage: %w", err)
	}

	routing := make(map[string]*monitoringcoverage.CheckRouting, len(coverage.Checks))
	for i := range coverage.Checks {
		routing[coverage.Checks[i].CheckUID] = &coverage.Checks[i]
	}

	for i := range rows {
		if check, ok := routing[rows[i].UID]; ok {
			rows[i].Routing = string(check.Routing)
			rows[i].PolicySource = string(check.PolicySource)
		}
	}

	return &InventoryResponse{Data: rows, GeneratedAt: instant(now)}, nil
}

// Incidents lists one page of the incidents overlapping the period, oldest
// first. cursor is the uid of the last incident of the previous page.
func (s *Service) Incidents(
	ctx context.Context, orgSlug string, params *Params, cursor string, limit int,
) (*IncidentsResponse, error) {
	org, err := s.organization(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()

	incidents, err := s.loadIncidents(ctx, org.UID, params)
	if err != nil {
		return nil, err
	}

	start := 0
	if cursor != "" {
		index := slices.IndexFunc(incidents, func(incident *models.Incident) bool { return incident.UID == cursor })
		if index < 0 {
			return nil, ErrInvalidCursor
		}

		start = index + 1
	}

	end := min(start+limit, len(incidents))
	page := incidents[start:end]

	out := &IncidentsResponse{
		Data:        incidentRows(ctx, newDirectory(s.db, org.UID), page),
		Summary:     incidentinsights.Compute(incidents, params.From, params.To, now).Summary,
		Pagination:  IncidentsPagination{Size: len(page)},
		Period:      periodOf(params),
		GeneratedAt: instant(now),
	}

	if end < len(incidents) {
		out.Pagination.Cursor = page[len(page)-1].UID
	}

	return out, nil
}

// Changes lists the changes of the period.
func (s *Service) Changes(ctx context.Context, orgSlug string, params *Params) (*ChangesResponse, error) {
	org, err := s.organization(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	rows, err := s.changeRows(ctx, newDirectory(s.db, org.UID), params)
	if err != nil {
		return nil, err
	}

	return &ChangesResponse{Data: rows, Period: periodOf(params), GeneratedAt: instant(s.now())}, nil
}

// Availability returns the per-check and SLO tables of the period, from the
// same report builder as availability.html.
func (s *Service) Availability(ctx context.Context, orgSlug string, params *Params) (*AvailabilityResponse, error) {
	org, err := s.organization(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	now := s.now().UTC()

	data, err := s.builder.BuildWindow(ctx, org, slo.Window{Start: params.From, End: params.To}, params.Timezone, now)
	if err != nil {
		return nil, fmt.Errorf("build availability report: %w", err)
	}

	checks := make([]AvailabilityCheck, 0, len(data.Checks))

	for i := range data.Checks {
		row := &data.Checks[i]
		check := AvailabilityCheck{UID: row.UID, Name: row.Name, HasData: row.HasData, DownAllPeriod: row.DownAllPeriod}

		if row.HasData {
			value := row.Availability
			check.AvailabilityPercent = &value
		}

		checks = append(checks, check)
	}

	slos := make([]AvailabilitySLO, 0, len(data.SLOs))

	for i := range data.SLOs {
		row := &data.SLOs[i]
		slos = append(slos, AvailabilitySLO{
			UID: row.UID, Name: row.Name, HasData: row.HasData, AttainmentPercent: row.Attainment,
			TargetPercent: row.Target, State: row.State, BudgetRemainingSeconds: int64(row.Budget.Seconds()),
		})
	}

	return &AvailabilityResponse{Data: checks, SLOs: slos, Period: periodOf(params), GeneratedAt: instant(now)}, nil
}

// Tokens lists the live evidence tokens of the organization, every member's,
// metadata only: never a value or a hash.
func (s *Service) Tokens(ctx context.Context, orgSlug string) (*EvidenceTokensResponse, error) {
	org, err := s.organization(ctx, orgSlug)
	if err != nil {
		return nil, err
	}

	tokens, err := s.db.ListOrgTokensByType(ctx, org.UID, []models.TokenType{models.TokenTypePAT})
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}

	dir := newDirectory(s.db, org.UID)
	now := s.now()
	out := make([]EvidenceToken, 0)

	for _, token := range tokens {
		if !auth.IsEvidenceScopes(auth.PATScopes(token)) || (token.ExpiresAt != nil && now.After(*token.ExpiresAt)) {
			continue
		}

		owner := token.UserUID
		out = append(out, EvidenceToken{
			UID: token.UID, Name: auth.PATName(token), OwnerUID: token.UserUID, OwnerEmail: dir.user(ctx, &owner),
			CreatedAt: token.CreatedAt, LastUsedAt: token.LastActiveAt, ExpiresAt: token.ExpiresAt,
		})
	}

	return &EvidenceTokensResponse{Data: out}, nil
}
