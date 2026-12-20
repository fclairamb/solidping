// Package onboarding answers how far an organization is through the
// getting-started guide (spec 2026-12-16-10). Every step is derived from the
// resources that exist: nothing is stored per step, so a user who sets things
// up through the API, or who joins an organization already configured, sees
// the truth. The dashboard card and the sidebar entry both read this answer.
package onboarding

import (
	"context"
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ErrOrganizationNotFound is returned when the organization slug is unknown.
var ErrOrganizationNotFound = errors.New("organization not found")

// Step ids, in display order. The list is open: a client must ignore an id it
// does not know.
const (
	StepCheck      = "check"
	StepAlerts     = "alerts"
	StepReport     = "report"
	StepStatusPage = "statusPage"
	StepTeam       = "team"
)

// Store is the narrow slice of db.Service the progress reads.
type Store interface {
	GetOrganizationBySlug(ctx context.Context, slug string) (*models.Organization, error)
	GetCheckStatusCounts(
		ctx context.Context, orgUID string, filter *models.ListChecksFilter,
	) ([]models.CheckStatusCount, error)
	ListChannels(ctx context.Context, filter *models.ListIntegrationsFilter) ([]*models.Integration, error)
	ListReportSchedules(ctx context.Context, orgUID string) ([]*models.ReportSchedule, error)
	ListStatusPages(ctx context.Context, orgUID string) ([]*models.StatusPage, error)
	CountMembersForOrg(ctx context.Context, orgUID string) (int, error)
	ListStateEntries(ctx context.Context, orgUID *string, keyPrefix string) ([]*models.StateEntry, error)
}

// Step is one step of the guide.
type Step struct {
	ID   string `json:"id"`
	Done bool   `json:"done"`
}

// Progress is the answer of GET /api/v1/orgs/:org/onboarding.
type Progress struct {
	Steps      []Step `json:"steps"`
	DoneCount  int    `json:"doneCount"`
	TotalCount int    `json:"totalCount"`
}

// Service computes the progress.
type Service struct {
	db Store
}

// NewService creates the onboarding service.
func NewService(store Store) *Service {
	return &Service{db: store}
}

// GetProgress returns the steps of the guide for the organization.
// canSeeInvitations is true when the caller may list invitations (admin or
// above): a plain member must not learn that one exists, so for them the
// member count alone decides the team step.
func (s *Service) GetProgress(ctx context.Context, orgSlug string, canSeeInvitations bool) (*Progress, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil || org == nil {
		return nil, ErrOrganizationNotFound
	}

	checkDone, err := s.hasCheck(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	alertsDone, err := s.hasNotifiableIntegration(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	reportDone, err := s.hasEnabledReportSchedule(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	pages, err := s.db.ListStatusPages(ctx, org.UID)
	if err != nil {
		return nil, fmt.Errorf("list status pages: %w", err)
	}

	teamDone, err := s.hasTeam(ctx, org.UID, canSeeInvitations)
	if err != nil {
		return nil, err
	}

	steps := []Step{
		{ID: StepCheck, Done: checkDone},
		{ID: StepAlerts, Done: alertsDone},
		{ID: StepReport, Done: reportDone},
		{ID: StepStatusPage, Done: len(pages) > 0},
		{ID: StepTeam, Done: teamDone},
	}

	done := 0

	for _, step := range steps {
		if step.Done {
			done++
		}
	}

	return &Progress{Steps: steps, DoneCount: done, TotalCount: len(steps)}, nil
}

// hasCheck tells whether the organization has a check of its own (spec
// 2026-12-16-23): total - samples >= 1, both counted by the query behind the
// check stats (not deleted, not internal; a sample is a check whose
// sample_state is set). The samples seeded at first boot do not tick the
// step; a sample the user kept or edited has lost its marker and does.
func (s *Service) hasCheck(ctx context.Context, orgUID string) (bool, error) {
	rows, err := s.db.GetCheckStatusCounts(ctx, orgUID, nil)
	if err != nil {
		return false, fmt.Errorf("count checks: %w", err)
	}

	own := 0
	for idx := range rows {
		own += rows[idx].Count - rows[idx].Samples
	}

	return own > 0, nil
}

// hasNotifiableIntegration: any enabled integration whose type can notify. A
// Freebox or Kubernetes data source delivers nothing and does not count.
func (s *Service) hasNotifiableIntegration(ctx context.Context, orgUID string) (bool, error) {
	enabled := true

	integrations, err := s.db.ListChannels(ctx, &models.ListIntegrationsFilter{
		OrganizationUID: orgUID,
		Enabled:         &enabled,
	})
	if err != nil {
		return false, fmt.Errorf("list integrations: %w", err)
	}

	for _, integration := range integrations {
		if integration.Enabled && models.CapabilitiesFor(integration.Type).CanNotify {
			return true, nil
		}
	}

	return false, nil
}

// hasEnabledReportSchedule: a disabled schedule sends nothing.
func (s *Service) hasEnabledReportSchedule(ctx context.Context, orgUID string) (bool, error) {
	schedules, err := s.db.ListReportSchedules(ctx, orgUID)
	if err != nil {
		return false, fmt.Errorf("list report schedules: %w", err)
	}

	for _, schedule := range schedules {
		if schedule.Enabled {
			return true, nil
		}
	}

	return false, nil
}

// hasTeam: more than one member, or a pending invitation the caller may see.
// Expired invitations are already dropped by ListStateEntries.
func (s *Service) hasTeam(ctx context.Context, orgUID string, canSeeInvitations bool) (bool, error) {
	members, err := s.db.CountMembersForOrg(ctx, orgUID)
	if err != nil {
		return false, fmt.Errorf("count members: %w", err)
	}

	if members > 1 {
		return true, nil
	}

	if !canSeeInvitations {
		return false, nil
	}

	entries, err := s.db.ListStateEntries(ctx, &orgUID, models.InviteStateKeyPrefix)
	if err != nil {
		return false, fmt.Errorf("list invitations: %w", err)
	}

	for _, entry := range entries {
		// The invitations list skips an entry without a value: so does this.
		if entry.Value != nil {
			return true, nil
		}
	}

	return false, nil
}
