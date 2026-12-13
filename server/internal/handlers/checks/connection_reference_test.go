package checks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
)

// connectionRefCase is one check type that names an integration connection in
// its config.
type connectionRefCase struct {
	checkType string
	connType  models.ConnectionType
	config    func(connUID string) map[string]any
	key       string
}

func connectionRefCases() []connectionRefCase {
	return []connectionRefCase{
		{
			checkType: "freebox_line",
			connType:  models.ConnectionTypeFreebox,
			key:       "connectionUid",
			config: func(connUID string) map[string]any {
				return map[string]any{"connectionUid": connUID, "linkType": "ftth"}
			},
		},
		{
			checkType: "kubernetes",
			connType:  models.ConnectionTypeKubernetes,
			key:       "clusterUid",
			config: func(connUID string) map[string]any {
				return map[string]any{
					"clusterUid": connUID, "namespace": "default", "kind": "Deployment", "name": "web",
				}
			},
		},
	}
}

func createConnection(
	t *testing.T, dbSvc db.Service, orgUID string, connType models.ConnectionType,
) *models.Integration {
	t.Helper()

	conn := models.NewIntegration(orgUID, connType, string(connType)+"-conn")
	require.NoError(t, dbSvc.CreateChannel(t.Context(), conn))

	return conn
}

// TestConnectionReferenceMustBelongToOrg pins that a check can only name a
// connection of its own organization, of the type it expects, on create and on
// update.
func TestConnectionReferenceMustBelongToOrg(t *testing.T) {
	t.Parallel()

	for _, tc := range connectionRefCases() {
		t.Run(tc.checkType, func(t *testing.T) {
			t.Parallel()
			r := require.New(t)
			ctx := t.Context()

			svc, dbSvc, org := setupSMTPDeliveryChecksService(t)

			other := models.NewOrganization("other-org", "Other Org")
			r.NoError(dbSvc.CreateOrganization(ctx, other))

			own := createConnection(t, dbSvc, org.UID, tc.connType)
			foreign := createConnection(t, dbSvc, other.UID, tc.connType)
			wrongType := createConnection(t, dbSvc, org.UID, models.ConnectionTypeWebhook)

			// Another organization's connection is refused, and reads as
			// missing so its existence is not disclosed.
			_, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
				Name: "foreign", Slug: "foreign", Type: tc.checkType, Config: tc.config(foreign.UID),
			})
			r.Error(err)
			r.ErrorContains(err, tc.key)
			r.ErrorContains(err, checks.ErrConnectionNotFound.Error())

			// A connection of the wrong type is refused.
			_, err = svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
				Name: "wrong", Slug: "wrong", Type: tc.checkType, Config: tc.config(wrongType.UID),
			})
			r.ErrorContains(err, checks.ErrConnectionNotFound.Error())

			// An unknown UID is refused.
			_, err = svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
				Name: "unknown", Slug: "unknown", Type: tc.checkType,
				Config: tc.config("00000000-0000-0000-0000-000000000000"),
			})
			r.ErrorContains(err, checks.ErrConnectionNotFound.Error())

			// A value that is not a UUID is refused the same way.
			_, err = svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
				Name: "garbage", Slug: "garbage", Type: tc.checkType, Config: tc.config("not-a-uuid"),
			})
			r.ErrorContains(err, checks.ErrConnectionNotFound.Error())

			// The org's own connection is accepted.
			created, err := svc.CreateCheck(ctx, org.Slug, checks.CreateCheckRequest{
				Name: "own", Slug: "own", Type: tc.checkType, Config: tc.config(own.UID),
			})
			r.NoError(err)

			// Repointing it at another organization's connection is refused.
			_, err = svc.UpdateCheck(ctx, org.Slug, created.UID, &checks.UpdateCheckRequest{
				Config: new(tc.config(foreign.UID)),
			})
			r.ErrorContains(err, checks.ErrConnectionNotFound.Error())
		})
	}
}
