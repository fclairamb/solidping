package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/fclairamb/solidping/server/internal/audit"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/handlers/base"
	"github.com/fclairamb/solidping/server/internal/i18n/recipient"
)

// Org two-factor requirement errors (spec 2026-12-13-10), both answered 409.
var (
	// ErrTwoFactorRequiredForActor refuses turning the requirement on for an
	// admin who has no second factor: they would lock themselves out.
	ErrTwoFactorRequiredForActor = errors.New("set up two-factor authentication on your own account first")
	// ErrTwoFactorEnforcedByServer refuses turning the requirement off while
	// the server-wide switch enforces it.
	ErrTwoFactorEnforcedByServer = errors.New("two-factor authentication is required by the server configuration")
)

// orgTwoFactorSettings is the two-factor part of GET /orgs/:org/settings.
type orgTwoFactorSettings struct {
	required          bool
	enforcedByServer  bool
	membersWithoutTwo int
}

// getOrgTwoFactorSettings reads the requirement and counts the members it
// blocks (or would block, when it is off).
func (s *Service) getOrgTwoFactorSettings(ctx context.Context, orgUID string) (*orgTwoFactorSettings, error) {
	required, err := s.orgParameterRequiresTwoFactor(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	without, err := s.membersWithoutTwoFactor(ctx, orgUID)
	if err != nil {
		return nil, err
	}

	enforced := s.ServerRequiresTwoFactor()

	return &orgTwoFactorSettings{
		required:          required || enforced,
		enforcedByServer:  enforced,
		membersWithoutTwo: len(without),
	}, nil
}

// membersWithoutTwoFactor lists the org members who have no second factor.
func (s *Service) membersWithoutTwoFactor(ctx context.Context, orgUID string) ([]*models.User, error) {
	members, err := s.db.ListMembersByOrg(ctx, orgUID)
	if err != nil {
		return nil, fmt.Errorf("list members: %w", err)
	}

	var without []*models.User

	for _, member := range members {
		if member.User == nil || member.User.DeletedAt != nil {
			continue
		}

		if !s.HasSecondFactor(ctx, member.User) {
			without = append(without, member.User)
		}
	}

	return without, nil
}

// validateRequireTwoFactor refuses a PATCH of requireTwoFactor before anything
// is written: off while the server enforces it, or on for an actor who has no
// second factor. The actor is the authenticated user RequireAuth put on the
// context; a call without one (a background caller) cannot prove it has one.
func (s *Service) validateRequireTwoFactor(ctx context.Context, value *bool) error {
	if value == nil {
		return nil
	}

	if !*value {
		if s.ServerRequiresTwoFactor() {
			return ErrTwoFactorEnforcedByServer
		}

		return nil
	}

	actor, _ := ctx.Value(base.ContextKeyUser).(*models.User)
	if !s.HasSecondFactor(ctx, actor) {
		return ErrTwoFactorRequiredForActor
	}

	return nil
}

// updateRequireTwoFactor stores the org parameter and, when the stored value
// changes, records the audit event and (on enabling) emails every member
// without a second factor through the job queue.
func (s *Service) updateRequireTwoFactor(ctx context.Context, org *models.Organization, value bool) error {
	previous, err := s.orgParameterRequiresTwoFactor(ctx, org.UID)
	if err != nil {
		return fmt.Errorf("read two-factor requirement: %w", err)
	}

	if value {
		err = s.db.SetOrgParameter(ctx, org.UID, models.ParamKeyAuthRequireTwoFactor, true, false)
	} else {
		err = s.db.DeleteOrgParameter(ctx, org.UID, models.ParamKeyAuthRequireTwoFactor)
	}

	if err != nil {
		return fmt.Errorf("set two-factor requirement: %w", err)
	}

	if previous == value {
		return nil
	}

	without, err := s.membersWithoutTwoFactor(ctx, org.UID)
	if err != nil {
		return err
	}

	eventType := models.EventTypeOrgTwoFactorRequirementDisabled
	if value {
		eventType = models.EventTypeOrgTwoFactorRequirementEnabled
	}

	audit.Record(ctx, s.db, org.UID, eventType,
		audit.Target{Type: "organization", UID: org.UID, Name: org.Slug},
		models.JSONMap{
			"actorUid":                audit.ActorFromContext(ctx).UserUID,
			"membersWithoutTwoFactor": len(without),
		})

	if value {
		s.notifyTwoFactorRequired(ctx, org, without)
	}

	return nil
}

// notifyTwoFactorRequired emails each member without a second factor that
// the org now requires one, with a link to their security page. Queued as
// email jobs, never sent inline in the PATCH.
func (s *Service) notifyTwoFactorRequired(ctx context.Context, org *models.Organization, members []*models.User) {
	baseURL := ""
	if s.fullCfg != nil {
		baseURL = s.fullCfg.Server.BaseURL
	}

	securityURL := fmt.Sprintf("%s%s/orgs/%s/account/security?enroll=required",
		strings.TrimRight(baseURL, "/"), config.DashboardBasePath, org.Slug)

	orgName := org.Name
	if orgName == "" {
		orgName = org.Slug
	}

	for _, member := range members {
		s.enqueueEmail(ctx, org.UID, member.Email, email.TemplateTwoFactorRequired, recipient.ForUser(member),
			map[string]any{
				"OrgName":      orgName,
				keySecurityURL: securityURL,
			},
		)
	}
}
