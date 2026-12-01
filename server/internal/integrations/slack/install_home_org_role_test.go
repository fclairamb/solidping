package slack

import (
	"context"
	"database/sql"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// homeOrgAuditEvent returns the single Slack home-workspace audit event of
// orgUID, failing when there is not exactly one.
func homeOrgAuditEvent(ctx context.Context, t *testing.T, svc *Service, orgUID string) *models.Event {
	t.Helper()

	events := homeOrgAuditEvents(ctx, t, svc, orgUID)
	require.Len(t, events, 1)

	return events[0]
}

// homeOrgAuditEvents lists the org.settings_updated events of orgUID that
// name the Slack home workspace.
func homeOrgAuditEvents(ctx context.Context, t *testing.T, svc *Service, orgUID string) []*models.Event {
	t.Helper()

	events, err := svc.db.ListEvents(ctx, &models.ListEventsFilter{
		OrganizationUID: orgUID,
		EventTypes:      []models.EventType{models.EventTypeOrgSettingsUpdated},
	})
	require.NoError(t, err)

	var out []*models.Event

	for _, event := range events {
		if event.Payload["team_id"] == memberTeamID {
			out = append(out, event)
		}
	}

	return out
}

// TestMemberInstallHomeOrgNeedsAdmin pins security finding BC6: a member
// install records the org as the workspace's home org (which arms Slack
// workspace auto-join) only when the installer is an org admin or owner. A
// `user`-role install still connects the workspace.
func TestMemberInstallHomeOrgNeedsAdmin(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		role     models.MemberRole
		wantHome bool
	}{
		{name: "user", role: models.MemberRoleUser, wantHome: false},
		{name: "admin", role: models.MemberRoleAdmin, wantHome: true},
		{name: "owner", role: models.MemberRoleOwner, wantHome: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc := setupInstallService(t, memberTeamID, nil)
			org, member := seedMemberOrgWithEmail(ctx, t, svc, tc.role, "member@acme.test", false)

			rec := runMemberCallback(ctx, t, svc, org, member)
			r.Equal(http.StatusFound, rec.Code)

			// The workspace is connected and keeps its bot token either way.
			conn, err := svc.db.GetChannelByPropertyForOrg(
				ctx, org.UID, string(models.ConnectionTypeSlack), "team_id", memberTeamID)
			r.NoError(err)
			r.NotEmpty(conn.SettingsPrivate)

			home, err := svc.db.GetOrganizationProviderByProviderID(ctx, models.ProviderTypeSlack, memberTeamID)
			if !tc.wantHome {
				r.ErrorIs(err, sql.ErrNoRows, "a user-role install records no home org")
				r.Empty(homeOrgAuditEvents(ctx, t, svc, org.UID))

				return
			}

			r.NoError(err)
			r.Equal(org.UID, home.OrganizationUID)

			event := homeOrgAuditEvent(ctx, t, svc, org.UID)
			r.Equal(homeOrgActionRecorded, event.Payload["action"])
			r.Equal([]any{homeOrgAuditField}, event.Payload["changed_fields"])
			r.Equal(models.ActorTypeUser, event.ActorType)
			r.NotNil(event.ActorUID)
			r.Equal(member.UID, *event.ActorUID)
		})
	}
}

// TestSlackLoginAfterMemberInstallNeedsAdminInstall checks the end-to-end
// effect of BC6: after a `user`-role member install, someone signing in from
// that Slack workspace (a public install with a Slack account of it) is not
// auto-admitted, it is left with a membership request. After an admin's
// install, workspace auto-join admits them (positive control).
func TestSlackLoginAfterMemberInstallNeedsAdminInstall(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		role        models.MemberRole
		wantPending bool
	}{
		{name: "user", role: models.MemberRoleUser, wantPending: true},
		{name: "admin", role: models.MemberRoleAdmin, wantPending: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx, svc := setupInstallService(t, memberTeamID, nil)
			org, member := seedMemberOrgWithEmail(ctx, t, svc, tc.role, "member@acme.test", false)

			rec := runMemberCallback(ctx, t, svc, org, member)
			r.Equal(http.StatusFound, rec.Code)

			result := runInstallCallback(ctx, t, svc)
			r.Equal(org.Slug, result.OrgSlug)
			r.Equal(tc.wantPending, result.Pending)

			joiner, err := svc.db.GetUserByEmail(ctx, slackInstallerEmail)
			r.NoError(err)

			_, err = svc.db.GetMemberByUserAndOrg(ctx, joiner.UID, org.UID)
			if tc.wantPending {
				r.ErrorIs(err, sql.ErrNoRows, "not admitted without an admin-armed home org")

				requests, listErr := svc.db.ListMembershipRequests(ctx,
					models.ListMembershipRequestsFilter{OrganizationUID: org.UID})
				r.NoError(listErr)
				r.Len(requests, 1)

				return
			}

			r.NoError(err, "workspace auto-join admits the Slack account")
		})
	}
}
