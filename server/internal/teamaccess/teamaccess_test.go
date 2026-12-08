package teamaccess_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/teamaccess"
)

// tree is root > child > leaf, plus a separate group other.
func tree() []*models.CheckGroup {
	root := &models.CheckGroup{UID: "root"}
	child := &models.CheckGroup{UID: "child", ParentUID: &root.UID}
	leaf := &models.CheckGroup{UID: "leaf", ParentUID: &child.UID}
	other := &models.CheckGroup{UID: "other"}

	return []*models.CheckGroup{root, child, leaf, other}
}

func ptr(s string) *string { return &s }

func TestForLinkedGroupsCoversTheSubtree(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	scope := teamaccess.ForLinkedGroups(tree(), []string{"child"})

	r.False(scope.Unrestricted())
	r.True(scope.Any())
	r.True(scope.CanEditGroup("child"))
	r.True(scope.CanEditGroup("leaf"))
	r.False(scope.CanEditGroup("root"), "a link never reaches up")
	r.False(scope.CanEditGroup("other"))
	r.ElementsMatch([]string{"child", "leaf"}, scope.Groups())

	r.True(scope.CanEditIn(ptr("leaf")))
	r.False(scope.CanEditIn(nil), "the top level needs the user role")
	r.False(scope.CanEditIn(ptr("")))
}

func TestFullAndNone(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	full := teamaccess.Full()
	r.True(full.Unrestricted())
	r.True(full.CanEditIn(nil))
	r.Nil(full.Groups())

	none := teamaccess.None()
	r.False(none.Any())
	r.False(none.CanEditGroup("root"))

	r.False(teamaccess.ForLinkedGroups(tree(), nil).Any())
	r.False(teamaccess.ForLinkedGroups(tree(), []string{"gone"}).Any(), "a link to a deleted group gives nothing")
}

func TestFromContextDefaultsToFull(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	r.True(teamaccess.FromContext(context.Background()).Unrestricted())

	ctx := teamaccess.WithScope(context.Background(), teamaccess.None())
	r.False(teamaccess.FromContext(ctx).Any())
}

type fakeStore struct {
	links []*models.TeamLink
	calls int
}

func (f *fakeStore) ListUserTeamLinks(
	_ context.Context, _, _ string, _ models.TeamEntityType,
) ([]*models.TeamLink, error) {
	f.calls++

	return f.links, nil
}

func (f *fakeStore) ListCheckGroups(context.Context, string) ([]*models.CheckGroup, error) {
	return tree(), nil
}

func TestResolve(t *testing.T) {
	t.Parallel()

	edit := &models.TeamLink{EntityUID: "child", Access: models.TeamAccessEdit}
	view := &models.TeamLink{EntityUID: "other", Access: models.TeamAccessView}

	t.Run("user role is unrestricted without reading teams", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		store := &fakeStore{links: []*models.TeamLink{edit}}
		scope, err := teamaccess.Resolve(context.Background(), store, "org", "u", models.MemberRoleUser)
		r.NoError(err)
		r.True(scope.Unrestricted())
		r.Zero(store.calls)
	})

	t.Run("viewer with an edit link", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		store := &fakeStore{links: []*models.TeamLink{edit, view}}
		scope, err := teamaccess.Resolve(context.Background(), store, "org", "u", models.MemberRoleViewer)
		r.NoError(err)
		r.True(scope.CanEditGroup("leaf"))
		r.False(scope.CanEditGroup("other"), "a view link gives no edit right")
	})

	t.Run("viewer with view links only", func(t *testing.T) {
		t.Parallel()
		r := require.New(t)

		store := &fakeStore{links: []*models.TeamLink{view}}
		scope, err := teamaccess.Resolve(context.Background(), store, "org", "u", models.MemberRoleViewer)
		r.NoError(err)
		r.False(scope.Any())
	})
}
