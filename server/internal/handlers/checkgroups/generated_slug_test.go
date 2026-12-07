//nolint:gosmopolitan // non-Latin names are the inputs under test
package checkgroups_test

// Coverage for slugs the server derives from a group name (issue #1282): a
// short or non-Latin name used to produce a slug the database rejected, which
// surfaced as a 500. SQLite enforces the same 3-100 length window as the
// Postgres constraint, so every create below would fail if the slug were bad.

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/checkgroups"
)

var groupSlugConstraint = regexp.MustCompile(`^[a-z][a-z0-9-]{2,99}$`)

func newGeneratedSlugService(t *testing.T) (*checkgroups.Service, string) {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	require.NoError(t, dbSvc.Initialize(t.Context()))

	org := models.NewOrganization("acmetech", "")
	require.NoError(t, dbSvc.CreateOrganization(context.Background(), org))

	return checkgroups.NewService(dbSvc), org.Slug
}

func TestCreateCheckGroupGeneratedSlugAlwaysStored(t *testing.T) {
	t.Parallel()

	svc, orgSlug := newGeneratedSlugService(t)
	ctx := context.Background()

	tests := []struct{ name, want string }{
		{"DE", "de-group"},
		{"A", "a-group"},
		{"1", "group"},
		{"日本", "group-2"},
		{"🚀", "group-3"},
		{"Été", "ete"},
		{"Paris", "paris"},
	}

	for _, tt := range tests {
		created, err := svc.CreateCheckGroup(ctx, orgSlug, checkgroups.CreateCheckGroupRequest{Name: tt.name})
		require.NoError(t, err, "creating a group named %q must not fail", tt.name)
		require.Equal(t, tt.want, created.Slug, "slug for %q", tt.name)
		require.Regexp(t, groupSlugConstraint, created.Slug)
	}
}

func TestCreateCheckGroupGeneratedSlugSuffix(t *testing.T) {
	t.Parallel()

	svc, orgSlug := newGeneratedSlugService(t)
	ctx := context.Background()

	first, err := svc.CreateCheckGroup(ctx, orgSlug, checkgroups.CreateCheckGroupRequest{Name: "DE"})
	require.NoError(t, err)
	require.Equal(t, "de-group", first.Slug)

	second, err := svc.CreateCheckGroup(ctx, orgSlug, checkgroups.CreateCheckGroupRequest{Name: "DE"})
	require.NoError(t, err)
	require.Equal(t, "de-group-2", second.Slug)

	// A name that fills the whole 100 characters still fits once suffixed.
	long := "a" + strings.Repeat("b", 120)
	for range 2 {
		created, errLong := svc.CreateCheckGroup(ctx, orgSlug, checkgroups.CreateCheckGroupRequest{Name: long})
		require.NoError(t, errLong)
		require.Regexp(t, groupSlugConstraint, created.Slug)
	}

	// A slug the caller typed is never renamed: a clash is a conflict.
	_, err = svc.CreateCheckGroup(ctx, orgSlug, checkgroups.CreateCheckGroupRequest{Name: "Other", Slug: "de-group"})
	require.ErrorIs(t, err, checkgroups.ErrSlugConflict)

	// A typed slug outside the 3-100 window is a validation error, not a 500.
	_, err = svc.CreateCheckGroup(ctx, orgSlug, checkgroups.CreateCheckGroupRequest{Name: "Other", Slug: "de"})
	require.ErrorIs(t, err, checkgroups.ErrInvalidSlugFormat)
}

func TestSuggestCheckGroupSlug(t *testing.T) {
	t.Parallel()

	svc, orgSlug := newGeneratedSlugService(t)
	ctx := context.Background()

	free, err := svc.SuggestSlug(ctx, orgSlug, "Core Services")
	require.NoError(t, err)
	require.Equal(t, checkgroups.SlugSuggestion{Slug: "core-services", Base: "core-services", Taken: false}, free)

	_, err = svc.CreateCheckGroup(ctx, orgSlug, checkgroups.CreateCheckGroupRequest{Name: "Core Services"})
	require.NoError(t, err)

	taken, err := svc.SuggestSlug(ctx, orgSlug, "Core Services")
	require.NoError(t, err)
	require.Equal(t, checkgroups.SlugSuggestion{Slug: "core-services-2", Base: "core-services", Taken: true}, taken)

	// The suggestion is what a create with no slug then stores.
	created, err := svc.CreateCheckGroup(ctx, orgSlug, checkgroups.CreateCheckGroupRequest{Name: "Core Services"})
	require.NoError(t, err)
	require.Equal(t, taken.Slug, created.Slug)

	empty, err := svc.SuggestSlug(ctx, orgSlug, "")
	require.NoError(t, err)
	require.Equal(t, "group", empty.Slug)

	_, err = svc.SuggestSlug(ctx, "no-such-org", "x")
	require.ErrorIs(t, err, checkgroups.ErrOrganizationNotFound)
}
