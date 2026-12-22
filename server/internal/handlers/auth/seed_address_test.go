package auth

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/defaults"
)

const seedWarning = "Email not sent to the default admin address"

// captureDefaultLog redirects slog's default logger for the test.
func captureDefaultLog(t *testing.T) *bytes.Buffer {
	t.Helper()

	var buf bytes.Buffer

	previous := slog.Default()

	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	return &buf
}

// TestMembershipRequestNeverMailsTheSeedAddress is issue #1726: an instance
// whose admin still has the published address told the project's mailbox who
// asked to join.
//
//nolint:paralleltest // slog.SetDefault
func TestMembershipRequestNeverMailsTheSeedAddress(t *testing.T) {
	for _, tc := range []struct {
		name        string
		secondAdmin string
		want        []string
	}{
		{"only admin on the seed address", "", []string{}},
		{"a second admin is still told", "alice@acme.com", []string{"alice@acme.com"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := require.New(t)
			w := newRequestWorld(t)
			logs := captureDefaultLog(t)

			seed := defaults.Email
			r.NoError(w.db.UpdateUser(w.ctx, w.admin.UID, &models.UserUpdate{Email: &seed}))

			if tc.secondAdmin != "" {
				w.member(t, tc.secondAdmin, models.MemberRoleAdmin)
			}

			summary, err := w.ask()
			r.NoError(err)
			r.Equal(models.MembershipRequestStatusPending, w.stored(t, summary.UID).Status)
			r.Equal(tc.want, w.mailed(t))
			r.Contains(logs.String(), seedWarning)
		})
	}
}

// TestPasswordResetForTheSeedAddress: the caller gets the answer every address
// gets, and no job is queued.
func TestPasswordResetForTheSeedAddress(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	w := newResetWorld(t)

	user := models.NewUser(defaults.Email)
	hash := "$plaintext$" + resetOldPassword
	user.PasswordHash = &hash
	r.NoError(w.db.CreateUser(w.ctx, user))

	resp, err := w.svc.RequestPasswordReset(w.ctx, RequestPasswordResetRequest{Email: defaults.Email}, "")
	r.NoError(err)

	jobs, err := w.db.ListJobs(w.ctx, nil, 0)
	r.NoError(err)
	r.Empty(jobs)

	control, err := w.svc.RequestPasswordReset(w.ctx, RequestPasswordResetRequest{Email: resetEmail}, "")
	r.NoError(err)
	r.Equal(control.Message, resp.Message, "nothing is revealed about the account")

	jobs, err = w.db.ListJobs(w.ctx, nil, 0)
	r.NoError(err)
	r.Len(jobs, 1)
}
