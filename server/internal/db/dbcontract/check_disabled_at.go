package dbcontract

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// runCheckDisabledAt checks that disabled_at records when a check was turned
// off: set by a disabled create and by a disable, kept by a later edit of the
// disabled check, cleared by an enable.
func runCheckDisabledAt(t *testing.T, fix *fixture) {
	t.Helper()

	must := require.New(t)
	ctx := t.Context()
	svc := fix.svc

	reload := func(uid string) *models.Check {
		check, err := svc.GetCheck(ctx, fix.org.UID, uid)
		must.NoError(err)

		return check
	}

	off := models.NewCheck(fix.org.UID, "da-created-off", "http")
	off.Enabled = false
	must.NoError(svc.CreateCheck(ctx, off))
	must.NotNil(reload(off.UID).DisabledAt)

	check := models.NewCheck(fix.org.UID, "da-live", "http")
	must.NoError(svc.CreateCheck(ctx, check))
	must.Nil(reload(check.UID).DisabledAt)

	enabled, disabled := true, false

	before := time.Now().Add(-time.Second)
	must.NoError(svc.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Enabled: &disabled}))
	first := reload(check.UID).DisabledAt
	must.NotNil(first)
	must.True(first.After(before), "disabled_at %s is before the disable", first)

	// A later save of the still-disabled check keeps the original time.
	time.Sleep(20 * time.Millisecond)
	name := "renamed"
	must.NoError(svc.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Enabled: &disabled, Name: &name}))
	must.True(first.Equal(*reload(check.UID).DisabledAt))

	must.NoError(svc.UpdateCheck(ctx, check.UID, &models.CheckUpdate{Enabled: &enabled}))
	must.Nil(reload(check.UID).DisabledAt)
}
