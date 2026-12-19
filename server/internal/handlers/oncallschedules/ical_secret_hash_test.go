package oncallschedules_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/oncallschedules"
)

// TestICalSecretIsHashedAtRest pins issue 1641 for on-call schedules: the
// plaintext feed secret is returned once on enable/rotate, the database stores
// only its SHA-256, the feed lookup hashes the presented secret, and a legacy
// plaintext row still resolves during the upgrade.
func TestICalSecretIsHashedAtRest(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, dbSvc, org := newTestService(t)
	alice := newTestUser(t, dbSvc, org.UID, "alice")

	mon := 0
	schedule, err := svc.CreateSchedule(t.Context(), &oncallschedules.CreateScheduleInput{
		OrganizationUID: org.UID,
		Name:            "Platform",
		Timezone:        "Europe/Paris",
		RotationType:    models.RotationTypeWeekly,
		HandoffTime:     "09:00",
		HandoffWeekday:  &mon,
		StartAt:         time.Now(),
		UserUIDs:        []string{alice.UID},
	})
	r.NoError(err)

	secret, err := svc.EnableICalFeed(t.Context(), org.UID, schedule.UID)
	r.NoError(err)
	r.NotEmpty(secret)

	rawSecret := func() string {
		var stored string
		r.NoError(dbSvc.DB().NewRaw(
			"SELECT ical_secret FROM on_call_schedules WHERE uid = ?", schedule.UID,
		).Scan(t.Context(), &stored))
		return stored
	}

	stored := rawSecret()
	r.Equal(models.HashOnCallICalSecret(secret), stored)
	r.NotEqual(secret, stored, "the plaintext secret never lands in the database")
	r.Len(stored, 64)

	// Plaintext lookup hashes the presented value and finds the schedule.
	got, err := svc.LookupScheduleByICalSecret(t.Context(), secret)
	r.NoError(err)
	r.Equal(schedule.UID, got.UID)

	// Legacy plaintext row (written before this change) still resolves.
	const legacy = "legacy-plaintext-ical-secret"
	_, err = dbSvc.DB().NewUpdate().Model((*models.OnCallSchedule)(nil)).
		Set("ical_secret = ?", legacy).
		Where("uid = ?", schedule.UID).
		Exec(t.Context())
	r.NoError(err)

	got, err = svc.LookupScheduleByICalSecret(t.Context(), legacy)
	r.NoError(err)
	r.Equal(schedule.UID, got.UID)

	// Rotate writes a fresh hash; the old secret stops resolving.
	next, err := svc.RotateICalFeed(t.Context(), org.UID, schedule.UID)
	r.NoError(err)
	r.NotEqual(secret, next)
	r.Equal(models.HashOnCallICalSecret(next), rawSecret())
	_, err = svc.LookupScheduleByICalSecret(t.Context(), legacy)
	r.ErrorIs(err, oncallschedules.ErrScheduleNotFound)

	// Disable clears the column.
	r.NoError(svc.DisableICalFeed(t.Context(), org.UID, schedule.UID))
	_, err = svc.LookupScheduleByICalSecret(t.Context(), next)
	r.ErrorIs(err, oncallschedules.ErrScheduleNotFound)
}
