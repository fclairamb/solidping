package sqlite

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestHashPlaintextPresentedTokensMigration pins issue 1641's startup
// migration: legacy plaintext subscriber confirm/unsubscribe tokens and iCal
// feed secrets are hashed in place, the consumed sentinel and already-hashed
// values are untouched, and a second run is a no-op.
func TestHashPlaintextPresentedTokensMigration(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	ctx := t.Context()

	svc, err := New(ctx, Config{InMemory: true})
	r.NoError(err)
	r.NoError(svc.Initialize(ctx))
	t.Cleanup(func() { _ = svc.Close() })

	org := models.NewOrganization("presented-tokens", "Presented Tokens")
	r.NoError(svc.CreateOrganization(ctx, org))

	page := models.NewStatusPage(org.UID, "Status", "presented-tokens")
	r.NoError(svc.CreateStatusPage(ctx, page))

	// A live subscriber whose tokens were rewritten to legacy plaintext.
	sub := models.NewStatusPageSubscriber(org.UID, page.UID, "legacy@example.com", models.SubscriberScopePage)
	sub.ConfirmToken = "seed-confirm"
	sub.UnsubscribeToken = "seed-unsubscribe"
	r.NoError(svc.CreateSubscriber(ctx, sub))

	// A confirmed row carries the consumed sentinel and must be left alone.
	confirmed := models.NewStatusPageSubscriber(org.UID, page.UID, "confirmed@example.com", models.SubscriberScopePage)
	confirmed.ConfirmToken = "seed-confirmed"
	confirmed.UnsubscribeToken = "seed-confirmed-unsub"
	r.NoError(svc.CreateSubscriber(ctx, confirmed))
	r.NoError(svc.ConfirmSubscriber(ctx, confirmed.UID, time.Now().UTC()))

	_, err = svc.DB().NewUpdate().Model((*models.StatusPageSubscriber)(nil)).
		Set("confirm_token = ?", "legacy-confirm-token").
		Set("unsubscribe_token = ?", "legacy-unsubscribe-token").
		Where("uid = ?", sub.UID).Exec(ctx)
	r.NoError(err)

	_, err = svc.DB().NewUpdate().Model((*models.StatusPageSubscriber)(nil)).
		Set("unsubscribe_token = ?", "legacy-confirmed-unsub").
		Where("uid = ?", confirmed.UID).Exec(ctx)
	r.NoError(err)

	schedule := models.NewOnCallSchedule(org.UID, "Platform", "UTC", models.RotationTypeDaily)
	r.NoError(svc.CreateOnCallSchedule(ctx, schedule))
	_, err = svc.DB().NewUpdate().Model((*models.OnCallSchedule)(nil)).
		Set("ical_secret = ?", "legacy-ical-secret").
		Where("uid = ?", schedule.UID).Exec(ctx)
	r.NoError(err)

	hashed, err := db.HashPlaintextPresentedTokens(ctx, svc.DB())
	r.NoError(err)
	r.Equal(4, hashed, "the live row's two tokens, the confirmed row's unsubscribe token and the schedule's secret")

	readSub := func(uid string) (confirm, unsub string) {
		var row struct {
			ConfirmToken     string `bun:"confirm_token"`
			UnsubscribeToken string `bun:"unsubscribe_token"`
		}
		r.NoError(svc.DB().NewSelect().TableExpr("status_page_subscriber").
			Column("confirm_token", "unsubscribe_token").
			Where("uid = ?", uid).Scan(ctx, &row))
		return row.ConfirmToken, row.UnsubscribeToken
	}

	confirm, unsub := readSub(sub.UID)
	r.Equal(models.HashSubscriberToken("legacy-confirm-token"), confirm)
	r.Equal(models.HashSubscriberToken("legacy-unsubscribe-token"), unsub)
	r.True(isHex64(confirm))
	r.True(isHex64(unsub))

	confirmedConfirm, confirmedUnsub := readSub(confirmed.UID)
	r.True(strings.HasPrefix(confirmedConfirm, "consumed:"), "the consumed sentinel is not hashed")
	r.Equal(models.HashSubscriberToken("legacy-confirmed-unsub"), confirmedUnsub)

	var storedSecret string
	r.NoError(svc.DB().NewRaw("SELECT ical_secret FROM on_call_schedules WHERE uid = ?", schedule.UID).
		Scan(ctx, &storedSecret))
	r.Equal(models.HashOnCallICalSecret("legacy-ical-secret"), storedSecret)
	r.True(isHex64(storedSecret))

	// The hashed rows still resolve through the lookup methods with the
	// plaintext value the user presents.
	found, err := svc.GetSubscriberByConfirmToken(ctx, "legacy-confirm-token")
	r.NoError(err)
	r.Equal(sub.UID, found.UID)
	found, err = svc.GetSubscriberByUnsubToken(ctx, "legacy-unsubscribe-token")
	r.NoError(err)
	r.Equal(sub.UID, found.UID)
	sched, err := svc.GetOnCallScheduleByICalSecret(ctx, "legacy-ical-secret")
	r.NoError(err)
	r.Equal(schedule.UID, sched.UID)

	// Second run is a no-op.
	again, err := db.HashPlaintextPresentedTokens(ctx, svc.DB())
	r.NoError(err)
	r.Zero(again)

	// A plaintext legacy row inserted after the migration still resolves via
	// the DB lookup's plaintext fallback.
	_, err = svc.DB().NewUpdate().Model((*models.OnCallSchedule)(nil)).
		Set("ical_secret = ?", "late-legacy-secret").
		Where("uid = ?", schedule.UID).Exec(ctx)
	r.NoError(err)
	sched, err = svc.GetOnCallScheduleByICalSecret(ctx, "late-legacy-secret")
	r.NoError(err)
	r.Equal(schedule.UID, sched.UID)
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}

	return strings.Trim(s, "0123456789abcdef") == ""
}
