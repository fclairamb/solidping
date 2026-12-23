package notifications

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/app/services"
	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/defaults"
	"github.com/fclairamb/solidping/server/internal/email"
	"github.com/fclairamb/solidping/server/internal/jobs/jobdef"
	"github.com/fclairamb/solidping/server/internal/signingkeys"
)

// TestEmailSender_Send_SkipsTheSeedAddress: the default admin address is taken
// out before the loop, so it neither gets the alert nor stops the others; alone,
// it fails the notification with the reason (issue #1726).
func TestEmailSender_Send_SkipsTheSeedAddress(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name    string
		to      []any
		want    []string
		wantErr error
	}{
		{"seed first, then alice", []any{"Admin <ADMIN@solidping.io>", "alice@acme.com"}, []string{"alice@acme.com"}, nil},
		{"seed alone", []any{defaults.Email}, nil, email.ErrSeedAddress},
		{"seed and an invalid address", []any{defaults.Email, "junk"}, nil, email.ErrSeedAddress},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			f := newSuppressionTestFixture(t)
			sender := &fakeEmailSender{}

			err := (&EmailSender{}).Send(t.Context(), &jobdef.JobContext{
				Services:  &services.Registry{EmailSender: sender, EmailFormatter: newTestFormatter(t)},
				AppConfig: &config.Config{Auth: config.AuthConfig{LinkKeys: signingkeys.Static([]byte("test-secret"))}},
				DBService: f.dbSvc,
				Logger:    slog.Default(),
			}, &Payload{
				EventType: eventTypeIncidentCreated,
				Check:     f.check,
				Incident:  f.newIncident(t, f.check.UID),
				Integration: &models.Integration{
					OrganizationUID: f.org.UID, Settings: models.JSONMap{"to": tc.to},
				},
			})
			r.ErrorIs(err, tc.wantErr)

			var got []string
			for _, msg := range sender.sent {
				got = append(got, msg.Recipients.To...)
			}

			r.Equal(tc.want, got)
		})
	}
}
