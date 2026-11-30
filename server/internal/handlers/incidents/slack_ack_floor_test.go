package incidents_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/incidents"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/jobs/jobtypes"
)

// TestSlackAckEnforcesTheMemberFloor: the Slack Acknowledge button cancels the
// pending escalation, so it gets the floor of the web ack route, like the
// Telegram variant: a live, joined member at role `user` or above. Anyone else
// (no linked user, a non-member, a removed member, a viewer) changes nothing,
// and the escalation job stays queued. A writer acks as their SolidPing
// account, with the Slack id kept on the event payload.
func TestSlackAckEnforcesTheMemberFloor(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		noUser   bool              // empty actor.UserUID: the Slack user is linked to nobody
		role     models.MemberRole // "" means no membership at all
		removed  bool
		wantErr  error
		wantActs bool
	}{
		{name: "unlinked slack user", noUser: true, wantErr: incidents.ErrNotOrgMember},
		{name: "non-member", wantErr: incidents.ErrNotOrgMember},
		{name: "removed member", role: models.MemberRoleUser, removed: true, wantErr: incidents.ErrNotOrgMember},
		{name: "viewer is read-only", role: models.MemberRoleViewer, wantErr: incidents.ErrRoleReadOnly},
		{name: "user may ack", role: models.MemberRoleUser, wantActs: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			ctx := t.Context()
			s := newResolveSetup(t)

			user := models.NewUser("slack-floor@acme.com")
			r.NoError(s.dbSvc.CreateUser(ctx, user))

			if tc.role != "" {
				member := models.NewOrganizationMember(s.org.UID, user.UID, tc.role)
				r.NoError(s.dbSvc.CreateOrganizationMember(ctx, member))

				if tc.removed {
					r.NoError(s.dbSvc.DeleteOrganizationMember(ctx, member.UID))
				}
			}

			// A pending paging job for this incident, standing in for the
			// escalation step the ack would cancel.
			pendingCfg, err := json.Marshal(jobtypes.NotificationJobConfig{
				ConnectionUID: s.connUID,
				IncidentUID:   s.incident.UID,
				EventType:     string(models.EventTypeIncidentEscalated),
			})
			r.NoError(err)
			_, err = s.jobs.CreateJob(ctx, s.org.UID, string(jobdef.JobTypeNotification), pendingCfg, nil)
			r.NoError(err)

			actor := models.ChatActor{SlackUserID: "U0FLOOR", SlackUsername: "floor", SlackTeamID: "T0ACME"}
			if !tc.noUser {
				actor.UserUID = user.UID
			}

			_, ackErr := s.svc.AcknowledgeIncidentFromSlack(ctx, s.org.UID, s.incident.UID, actor)

			got, err := s.dbSvc.GetIncident(ctx, s.org.UID, s.incident.UID)
			r.NoError(err)

			if !tc.wantActs {
				r.ErrorIs(ackErr, tc.wantErr)
				r.Nil(got.AcknowledgedAt, "a refused ack must leave the incident unacknowledged")
				r.Equal(1, pendingNotificationJobs(t, s.dbSvc, s.org.UID),
					"a refused ack must leave the escalation queued")

				for _, ev := range listIncidentEvents(t, s.dbSvc, s.org.UID, s.incident.UID) {
					r.NotEqual(models.EventTypeIncidentAcknowledged, ev.EventType)
				}

				return
			}

			r.NoError(ackErr)
			r.NotNil(got.AcknowledgedAt)
			r.NotNil(got.AcknowledgedBy)
			r.Equal(user.UID, *got.AcknowledgedBy)
			r.Equal(len(pendingAckNoticeJobs(t, s, s.org.UID)), pendingNotificationJobs(t, s.dbSvc, s.org.UID),
				"the escalation job must have been cancelled: only the ack notices remain")

			var ackEvent *models.Event

			for _, ev := range listIncidentEvents(t, s.dbSvc, s.org.UID, s.incident.UID) {
				if ev.EventType == models.EventTypeIncidentAcknowledged {
					ackEvent = ev
				}
			}

			r.NotNil(ackEvent)
			r.NotNil(ackEvent.ActorUID)
			r.Equal(user.UID, *ackEvent.ActorUID, "the event names the SolidPing user")
			r.Equal("U0FLOOR", ackEvent.Payload["slack_user_id"], "the Slack id stays on the payload")
			r.Equal("floor", ackEvent.Payload["slack_username"])
		})
	}
}
