package checkgroups_test

// Coverage for nested check groups (spec 2026-12-08-02): the parentUid a group
// is created or moved with is checked for existence, cycles and depth.

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/db/sqlite"
	"github.com/fclairamb/solidping/server/internal/handlers/checkgroups"
)

func newParentService(t *testing.T, slug string) (*checkgroups.Service, string) {
	t.Helper()

	dbSvc, err := sqlite.New(t.Context(), sqlite.Config{InMemory: true})
	require.NoError(t, err)
	t.Cleanup(func() { _ = dbSvc.Close() })
	require.NoError(t, dbSvc.Initialize(t.Context()))

	org := models.NewOrganization(slug, "")
	require.NoError(t, dbSvc.CreateOrganization(context.Background(), org))

	return checkgroups.NewService(dbSvc), org.Slug
}

func ptr(s string) *string { return &s }

func TestCheckGroupParentCreateAndMove(t *testing.T) {
	t.Parallel()

	svc, org := newParentService(t, "acme-parent")
	ctx := context.Background()

	root, err := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{Name: "Platform"})
	require.NoError(t, err)
	require.Nil(t, root.ParentUID)

	// A parent can be referenced by slug.
	child, err := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{
		Name: "Payments", ParentUID: ptr(root.Slug),
	})
	require.NoError(t, err)
	require.NotNil(t, child.ParentUID)
	require.Equal(t, root.UID, *child.ParentUID)

	leaf, err := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{
		Name: "Card API", ParentUID: &child.UID,
	})
	require.NoError(t, err)
	require.Equal(t, child.UID, *leaf.ParentUID)

	got, err := svc.GetCheckGroup(ctx, org, leaf.UID)
	require.NoError(t, err)
	require.Equal(t, child.UID, *got.ParentUID)

	// Moving to the top level with an empty string.
	top, err := svc.UpdateCheckGroup(ctx, org, leaf.UID, checkgroups.UpdateCheckGroupRequest{ParentUID: ptr("")})
	require.NoError(t, err)
	require.Nil(t, top.ParentUID)

	// Omitting parentUid leaves the parent untouched.
	still, err := svc.UpdateCheckGroup(ctx, org, child.UID, checkgroups.UpdateCheckGroupRequest{Name: ptr("Payments 2")})
	require.NoError(t, err)
	require.Equal(t, root.UID, *still.ParentUID)
}

func TestCheckGroupParentRefusals(t *testing.T) {
	t.Parallel()

	svc, org := newParentService(t, "acme-refusals")
	ctx := context.Background()

	l1, err := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{Name: "Level one"})
	require.NoError(t, err)
	l2, err := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{Name: "Level two", ParentUID: &l1.UID})
	require.NoError(t, err)
	l3, err := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{Name: "Level three", ParentUID: &l2.UID})
	require.NoError(t, err)
	other, err := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{Name: "Other"})
	require.NoError(t, err)
	otherChild, err := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{
		Name: "Other child", ParentUID: &other.UID,
	})
	require.NoError(t, err)

	tests := []struct {
		name string
		run  func() error
		want error
	}{
		{
			name: "unknown parent on create",
			run: func() error {
				_, errRun := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{
					Name: "Lost", ParentUID: ptr("no-such-group"),
				})
				return errRun
			},
			want: checkgroups.ErrParentNotFound,
		},
		{
			name: "fourth level on create",
			run: func() error {
				_, errRun := svc.CreateCheckGroup(ctx, org, checkgroups.CreateCheckGroupRequest{
					Name: "Level four", ParentUID: &l3.UID,
				})
				return errRun
			},
			want: checkgroups.ErrTooDeep,
		},
		{
			name: "under itself",
			run: func() error {
				_, errRun := svc.UpdateCheckGroup(ctx, org, l1.UID, checkgroups.UpdateCheckGroupRequest{ParentUID: &l1.UID})
				return errRun
			},
			want: checkgroups.ErrParentCycle,
		},
		{
			name: "under its own descendant",
			run: func() error {
				_, errRun := svc.UpdateCheckGroup(ctx, org, l1.UID, checkgroups.UpdateCheckGroupRequest{ParentUID: &l3.UID})
				return errRun
			},
			want: checkgroups.ErrParentCycle,
		},
		{
			name: "moving a subtree too deep",
			run: func() error {
				// other > otherChild is two levels; under l2 it would reach four.
				_, errRun := svc.UpdateCheckGroup(ctx, org, other.UID, checkgroups.UpdateCheckGroupRequest{ParentUID: &l2.UID})
				return errRun
			},
			want: checkgroups.ErrTooDeep,
		},
	}

	for _, tc := range tests {
		require.ErrorIs(t, tc.run(), tc.want, tc.name)
	}

	// Positive control: the same two-level subtree fits under level one.
	moved, err := svc.UpdateCheckGroup(ctx, org, other.UID, checkgroups.UpdateCheckGroupRequest{ParentUID: &l1.UID})
	require.NoError(t, err)
	require.Equal(t, l1.UID, *moved.ParentUID)

	child, err := svc.GetCheckGroup(ctx, org, otherChild.UID)
	require.NoError(t, err)
	require.Equal(t, other.UID, *child.ParentUID)
}
