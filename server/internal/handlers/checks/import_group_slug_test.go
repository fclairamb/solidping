//nolint:gosmopolitan // non-Latin group names are the inputs under test
package checks_test

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	entcore "github.com/fclairamb/solidping/server/internal/entitlements"
	"github.com/fclairamb/solidping/server/internal/handlers/checks"
	"github.com/fclairamb/solidping/server/internal/notifier"
)

// TestImportCreatesGroupsWithValidUniqueSlugs covers the groups an import
// auto-creates (issue #1282): a short or non-Latin group name used to give a
// slug the database rejected, and two names deriving the same slug collided on
// the unique index. SQLite enforces the 3-100 length window too, so the old
// derivation fails this test on the first entry.
func TestImportCreatesGroupsWithValidUniqueSlugs(t *testing.T) {
	t.Parallel()
	r := require.New(t)
	ctx := t.Context()

	dbSvc, err := sqlite.New(ctx, sqlite.Config{InMemory: true})
	r.NoError(err)
	r.NoError(dbSvc.Initialize(ctx))
	t.Cleanup(func() { _ = dbSvc.Close() })

	org := models.NewOrganization("acmetech", "")
	r.NoError(dbSvc.CreateOrganization(ctx, org))

	entSvc := entcore.NewService(dbSvc, entcore.DefaultsFor(config.DeploymentModeSelfHosted), 0)
	svc := checks.NewService(dbSvc, notifier.NewLocalEventNotifier(), disabledCreds(t), entSvc)

	entry := func(slug, group string) checks.ExportCheck {
		return checks.ExportCheck{
			Name: slug, Slug: slug, Type: "http", Enabled: true, Group: group,
			Config: map[string]any{"url": "https://acme.com/" + slug},
		}
	}

	doc := &checks.ExportDocument{Version: 1, Organization: org.Slug, Checks: []checks.ExportCheck{
		entry("check-de", "DE"),
		entry("check-jp", "日本"),
		entry("check-eu-1", "EU West"),
		entry("check-eu-2", "eu-west"),
	}}

	result, err := svc.ImportChecks(ctx, org.Slug, doc, false)
	r.NoError(err)
	r.Empty(result.Errors)
	r.Equal(4, result.Created)

	groups, err := dbSvc.ListCheckGroups(ctx, org.UID)
	r.NoError(err)

	got := make([]string, 0, len(groups))
	for _, g := range groups {
		r.Regexp(`^[a-z][a-z0-9-]{2,99}$`, g.Slug)
		got = append(got, g.Slug)
	}

	sort.Strings(got)
	r.Equal([]string{"de-group", "eu-west", "eu-west-2", "group"}, got)
}
