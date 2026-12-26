package checks_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/crypto/credentials"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

func snmpCheckReq() checks.CreateCheckRequest {
	return checks.CreateCheckRequest{
		Name: "nas", Slug: "nas", Type: "snmp",
		Config: map[string]any{
			"host": "10.0.0.1", "oid": "1.3.6.1.2.1.1.3.0", "community": "s3cr3t-acme",
		},
	}
}

// TestCloneCopiesSecrets: the copy runs with the credentials of its source,
// and the response still never shows them.
func TestCloneCopiesSecrets(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, dbSvc, creds, org := setupEncryptedChecksServiceCreds(t)
	ctx := t.Context()

	source, err := svc.CreateCheck(ctx, org.Slug, snmpCheckReq())
	r.NoError(err)

	clone, err := svc.CloneCheck(ctx, org.Slug, source.UID, &checks.CloneCheckRequest{})
	r.NoError(err)
	r.True(*clone.Enabled)
	r.NotContains(clone.Config, "community")
	r.Contains(clone.ConfigPrivateKeys, "community")

	row, err := dbSvc.GetCheck(ctx, org.UID, clone.UID)
	r.NoError(err)
	r.Equal("s3cr3t-acme", decryptPrivate(t, creds, row)["community"])

	// The copy is independent: new secrets on it leave the source alone.
	changed := map[string]any{"host": "10.0.0.1", "oid": "1.3.6.1.2.1.1.3.0", "community": "other"}
	_, err = svc.UpdateCheck(ctx, org.Slug, clone.UID, &checks.UpdateCheckRequest{Config: &changed})
	r.NoError(err)

	sourceRow, err := dbSvc.GetCheck(ctx, org.UID, source.UID)
	r.NoError(err)
	r.Equal("s3cr3t-acme", decryptPrivate(t, creds, sourceRow)["community"])
}

// TestCloneCopiesSealedSecrets: secrets only the agents can open are copied as
// they are, whether the server or the browser sealed them, and the job of the
// clone carries them.
func TestCloneCopiesSealedSecrets(t *testing.T) {
	t.Parallel()

	for _, browser := range []bool{false, true} {
		name := "sealed by the server"
		if browser {
			name = "sealed by the browser"
		}

		t.Run(name, func(t *testing.T) {
			t.Parallel()

			r := require.New(t)
			svc, dbSvc, org, keys := setupBrowserSealing(t, sqliteSealingEnv)
			ctx := t.Context()

			req := snmpCheckReq()
			req.Regions = []string{sealTestRegion}

			want := map[string]any{"community": "s3cr3t-acme"}

			if browser {
				delete(req.Config, "community")
				req.SealedSecrets = clientSeal(t, want, keys.X25519Recipient)
			}

			source, err := svc.CreateCheck(ctx, org.Slug, req)
			r.NoError(err)

			clone, err := svc.CloneCheck(ctx, org.Slug, source.UID, &checks.CloneCheckRequest{})
			r.NoError(err)
			r.True(*clone.Enabled)

			row, err := dbSvc.GetCheck(ctx, org.UID, clone.UID)
			r.NoError(err)
			r.Nil(row.ConfigPrivate, "the server still holds no copy it can open")
			r.NotNil(row.ConfigSealed)
			r.NotContains(row.Config, "community", "the validation placeholder is never stored")

			secrets, err := credentials.UnsealWithIdentity(keys.X25519Identity, *row.ConfigSealed)
			r.NoError(err)
			r.Equal("s3cr3t-acme", secrets["community"])

			jobs, err := dbSvc.ListCheckJobsByCheckUID(ctx, clone.UID)
			r.NoError(err)
			r.Len(jobs, 1)
			r.Equal(row.ConfigSealed, jobs[0].ConfigSealed)
		})
	}
}

// TestCloneWithoutEditRightLeavesSecrets: someone who may clone a check but not
// edit it gets a copy without its secrets, which they could otherwise send to
// a host of their own, and that copy does not run until it is enabled.
func TestCloneWithoutEditRightLeavesSecrets(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	svc, dbSvc, _, org := setupEncryptedChecksServiceCreds(t)
	ctx := t.Context()

	mine := models.NewCheckGroup(org.UID, "Mine", "mine")
	r.NoError(dbSvc.CreateCheckGroup(ctx, mine))

	req := httpCheckReq()
	req.Config = map[string]any{"url": "https://acme.com", "basicAuth": "alice:hunter2"}
	source, err := svc.CreateCheck(ctx, org.Slug, req)
	r.NoError(err)

	member := teamaccess.WithScope(ctx, teamaccess.ForLinkedGroups([]*models.CheckGroup{mine}, []string{mine.UID}))

	for name, caller := range map[string]context.Context{"team": member, "demo": demoCtx("visitor")} {
		clone, cloneErr := svc.CloneCheck(caller, org.Slug, source.UID, &checks.CloneCheckRequest{CheckGroupUID: &mine.UID})
		r.NoError(cloneErr, name)
		r.False(*clone.Enabled, name)
		r.Empty(clone.ConfigPrivateKeys, name)

		row, rowErr := dbSvc.GetCheck(ctx, org.UID, clone.UID)
		r.NoError(rowErr, name)
		r.Nil(row.ConfigPrivate, name)
		r.Nil(row.ConfigSealed, name)
	}

	// Positive control: moved into their group, the same check is theirs to
	// edit, and its secrets follow.
	_, err = svc.UpdateCheck(ctx, org.Slug, source.UID, &checks.UpdateCheckRequest{CheckGroupUID: &mine.UID})
	r.NoError(err)

	clone, err := svc.CloneCheck(member, org.Slug, source.UID, &checks.CloneCheckRequest{})
	r.NoError(err)
	r.True(*clone.Enabled)
	r.Contains(clone.ConfigPrivateKeys, "basicAuth")
}
