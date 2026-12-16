package members

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/escalationcoverage"
)

// MemberChannelCoverage describes ONE delivery channel a member has configured:
// type and flags only, never the contact value (escalationcoverage.ChannelCoverage).
type MemberChannelCoverage = escalationcoverage.ChannelCoverage

// MemberCoverageResponse is one member's paging coverage.
type MemberCoverageResponse struct {
	UserUID  string                  `json:"userUid"`
	Email    string                  `json:"email"`
	Name     string                  `json:"name,omitempty"`
	Role     string                  `json:"role"`
	Channels []MemberChannelCoverage `json:"channels"`
	// EmailFallbackOnly is the signal this endpoint exists for: nothing but
	// email can reach this person. Escalation still pages them (the silent
	// email fallback in job_escalation_step.go), but at 3am an email is not a
	// page — so an admin rostering them on-call deserves a warning.
	EmailFallbackOnly bool `json:"emailFallbackOnly"`
}

// ListMemberCoverageResponse wraps the coverage list.
type ListMemberCoverageResponse struct {
	Data []*MemberCoverageResponse `json:"data"`
}

// ListCoverage returns per-member paging coverage for an organization.
//
// Routes are normally `users/me`-scoped; this is the one admin-only view over
// them, and it exposes channel TYPES and verification flags only — never a
// contact value.
func (s *Service) ListCoverage(ctx context.Context, orgSlug string) (*ListMemberCoverageResponse, error) {
	org, err := s.db.GetOrganizationBySlug(ctx, orgSlug)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrOrganizationNotFound
		}

		return nil, err
	}

	members, err := s.db.ListMembersByOrg(ctx, org.UID)
	if err != nil {
		return nil, err
	}

	response := &ListMemberCoverageResponse{
		Data: make([]*MemberCoverageResponse, 0, len(members)),
	}

	for _, member := range members {
		user, userErr := s.db.GetUser(ctx, member.UserUID)
		if userErr != nil {
			continue // Skip members with missing users, like ListMembers does.
		}

		routes, routesErr := s.db.ListUserContactsWithRoutes(ctx, member.UserUID, org.UID)
		if routesErr != nil {
			return nil, fmt.Errorf("list coverage for %s: %w", member.UserUID, routesErr)
		}

		response.Data = append(response.Data, buildCoverage(user, member, routes))
	}

	return response, nil
}

// buildCoverage projects a member's routes down to the admin-visible shape.
// The projection lives in escalationcoverage so the monitoring coverage report
// shows exactly the same channels and the same email-only flag.
func buildCoverage(
	user *models.User, member *models.OrganizationMember, routes []*models.UserNotificationRoute,
) *MemberCoverageResponse {
	channels, emailOnly := escalationcoverage.MemberChannels(routes)

	return &MemberCoverageResponse{
		UserUID:           user.UID,
		Email:             user.Email,
		Name:              user.Name,
		Role:              string(member.Role),
		Channels:          channels,
		EmailFallbackOnly: emailOnly,
	}
}
