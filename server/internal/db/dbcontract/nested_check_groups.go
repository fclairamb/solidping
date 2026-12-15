package dbcontract

import (
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// titleOnChild names the maintenance window scoped to the child group.
const titleOnChild = "On child"

// titleOnLeafCheck names the maintenance window scoped to the leaf check.
const titleOnLeafCheck = "On leaf check"

// nestedGroupsEnv is a three-level tree (root > child > leaf) and a sibling,
// with one check in each, in an org of its own so org-wide counts are exact.
type nestedGroupsEnv struct {
	orgUID                   string
	root, child, leaf, other *models.CheckGroup
	inRoot, inChild, inLeaf  *models.Check
	inOther                  *models.Check
}

func newNestedGroupsEnv(t *testing.T, fix *fixture) *nestedGroupsEnv {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	org := models.NewOrganization("nested-groups-org", "Nested Groups Org")
	must.NoError(svc.CreateOrganization(ctx, org))

	env := &nestedGroupsEnv{orgUID: org.UID}

	env.root = models.NewCheckGroup(org.UID, "Root", "nested-root")
	env.child = models.NewCheckGroup(org.UID, "Child", "nested-child")
	env.child.ParentUID = &env.root.UID
	env.leaf = models.NewCheckGroup(org.UID, "Leaf", "nested-leaf")
	env.leaf.ParentUID = &env.child.UID
	env.other = models.NewCheckGroup(org.UID, "Other", "nested-other")

	for _, group := range []*models.CheckGroup{env.root, env.child, env.leaf, env.other} {
		must.NoError(svc.CreateCheckGroup(ctx, group))
	}

	newMember := func(slug string, group *models.CheckGroup) *models.Check {
		check := models.NewCheck(org.UID, slug, "http")
		check.CheckGroupUID = &group.UID
		must.NoError(svc.CreateCheck(ctx, check))

		return check
	}

	env.inRoot = newMember("nested-in-root", env.root)
	env.inChild = newMember("nested-in-child", env.child)
	env.inLeaf = newMember("nested-in-leaf", env.leaf)
	env.inOther = newMember("nested-in-other", env.other)

	return env
}

// runNestedCheckGroups: everything that targets a group covers its sub-groups
// (spec 2026-12-08-02), through the one SQL fragment db.CheckGroupSubtreeSQL.
func runNestedCheckGroups(t *testing.T, fix *fixture) {
	t.Helper()

	env := newNestedGroupsEnv(t, fix)

	t.Run("parent_persisted", func(t *testing.T) { nestedParentPersisted(t, fix, env) })
	t.Run("subtree_filters", func(t *testing.T) { nestedSubtreeFilters(t, fix, env) })
	t.Run("status_rollup", func(t *testing.T) { nestedStatusRollup(t, fix, env) })
	t.Run("maintenance_windows", func(t *testing.T) { nestedMaintenanceWindows(t, fix, env) })
	t.Run("declared_incidents", func(t *testing.T) { nestedDeclaredIncidents(t, fix, env) })
	t.Run("escalation_inheritance", func(t *testing.T) { nestedEscalation(t, fix, env) })
	t.Run("move_and_delete", func(t *testing.T) { nestedMoveAndDelete(t, fix, env) })
}

func nestedParentPersisted(t *testing.T, fix *fixture, env *nestedGroupsEnv) {
	t.Helper()

	must := require.New(t)

	leaf, err := fix.svc.GetCheckGroup(t.Context(), env.orgUID, env.leaf.UID)
	must.NoError(err)
	must.NotNil(leaf.ParentUID)
	must.Equal(env.child.UID, *leaf.ParentUID)

	root, err := fix.svc.GetCheckGroup(t.Context(), env.orgUID, env.root.UID)
	must.NoError(err)
	must.Nil(root.ParentUID)
}

func nestedSubtreeFilters(t *testing.T, fix *fixture, env *nestedGroupsEnv) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)

	listed := func(groupUID string) []string {
		checks, _, err := fix.svc.ListChecks(ctx, env.orgUID, &models.ListChecksFilter{CheckGroupUID: &groupUID})
		must.NoError(err)

		out := make([]string, 0, len(checks))
		for _, check := range checks {
			out = append(out, check.UID)
		}

		sort.Strings(out)

		return out
	}

	sorted := func(uids ...string) []string {
		sort.Strings(uids)

		return uids
	}

	must.Equal(sorted(env.inRoot.UID, env.inChild.UID, env.inLeaf.UID), listed(env.root.UID))
	must.Equal(sorted(env.inChild.UID, env.inLeaf.UID), listed(env.child.UID))
	must.Equal([]string{env.inLeaf.UID}, listed(env.leaf.UID))
	must.Equal([]string{env.inOther.UID}, listed(env.other.UID))

	uids, err := fix.svc.ListCheckUIDsByGroup(ctx, env.orgUID, env.child.UID)
	must.NoError(err)
	must.Equal(sorted(env.inChild.UID, env.inLeaf.UID), sorted(uids...))

	groups, err := fix.svc.ListCheckGroups(ctx, env.orgUID)
	must.NoError(err)

	for _, group := range groups {
		if group.UID == env.root.UID {
			must.Equal(1, group.CheckCount, "checkCount stays the direct members")
		}
	}
}

func nestedStatusRollup(t *testing.T, fix *fixture, env *nestedGroupsEnv) {
	t.Helper()

	must := require.New(t)

	counts, err := fix.svc.GetCheckGroupStatusCounts(t.Context(), env.orgUID)
	must.NoError(err)

	total := func(groupUID string) int {
		sum := 0
		for _, count := range counts[groupUID] {
			sum += count
		}

		return sum
	}

	must.Equal(3, total(env.root.UID))
	must.Equal(2, total(env.child.UID))
	must.Equal(1, total(env.leaf.UID))
	must.Equal(1, total(env.other.UID))
}

func nestedMaintenanceWindows(t *testing.T, fix *fixture, env *nestedGroupsEnv) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	now := time.Now()

	onChild := models.NewMaintenanceWindow(env.orgUID, titleOnChild, now, now.Add(time.Hour))
	must.NoError(svc.CreateMaintenanceWindow(ctx, onChild))
	must.NoError(svc.SetMaintenanceWindowChecks(ctx, onChild.UID, nil, []string{env.child.UID}))

	onLeafCheck := models.NewMaintenanceWindow(env.orgUID, titleOnLeafCheck, now, now.Add(time.Hour))
	must.NoError(svc.CreateMaintenanceWindow(ctx, onLeafCheck))
	must.NoError(svc.SetMaintenanceWindowChecks(ctx, onLeafCheck.UID, []string{env.inLeaf.UID}, nil))

	titles := func(windows []*models.MaintenanceWindow, err error) []string {
		must.NoError(err)

		out := make([]string, 0, len(windows))
		for _, window := range windows {
			out = append(out, window.Title)
		}

		sort.Strings(out)

		return out
	}

	// A check is in a window that targets its group or a group above it.
	must.Equal([]string{titleOnChild, titleOnLeafCheck}, titles(svc.ListMaintenanceWindowsForCheck(ctx, env.inLeaf.UID)))
	must.Equal([]string{titleOnChild}, titles(svc.ListMaintenanceWindowsForCheck(ctx, env.inChild.UID)))
	must.Empty(titles(svc.ListMaintenanceWindowsForCheck(ctx, env.inRoot.UID)))

	// A group is in a window on itself, on a group above it, or on a check
	// of its subtree.
	must.Equal([]string{titleOnChild, titleOnLeafCheck},
		titles(svc.ListMaintenanceWindowsForCheckGroup(ctx, env.leaf.UID)))
	must.Equal([]string{titleOnLeafCheck}, titles(svc.ListMaintenanceWindowsForCheckGroup(ctx, env.root.UID)))
	must.Empty(titles(svc.ListMaintenanceWindowsForCheckGroup(ctx, env.other.UID)))

	must.NoError(svc.DeleteMaintenanceWindow(ctx, env.orgUID, onChild.UID))
	must.NoError(svc.DeleteMaintenanceWindow(ctx, env.orgUID, onLeafCheck.UID))
}

func nestedDeclaredIncidents(t *testing.T, fix *fixture, env *nestedGroupsEnv) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	incident := declaredIncident(env.orgUID, "", "nested")
	must.NoError(svc.CreateIncidentWithTargets(ctx, incident, []*models.IncidentTarget{
		models.NewIncidentGroupTarget(env.orgUID, incident.UID, env.child.UID, nil),
	}))

	covering, err := svc.FindCoveringDeclaredIncident(ctx, env.orgUID, env.inLeaf.UID, env.leaf.UID)
	must.NoError(err, "a target on a group above the check's group covers it")
	must.Equal(incident.UID, covering.UID)

	_, err = svc.FindCoveringDeclaredIncident(ctx, env.orgUID, env.inRoot.UID, env.root.UID)
	must.Error(err, "a target on a sub-group does not cover the group above it")

	listed, _, err := svc.ListIncidents(ctx, &models.ListIncidentsFilter{
		OrganizationUID:         env.orgUID,
		CheckUIDs:               []string{env.inLeaf.UID},
		IncludeCoveringDeclared: true,
	})
	must.NoError(err)
	must.Len(listed, 1)
	must.Equal(incident.UID, listed[0].UID)
}

func nestedEscalation(t *testing.T, fix *fixture, env *nestedGroupsEnv) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	before, err := svc.CountChecksInheritingOrgDefault(ctx, env.orgUID)
	must.NoError(err)
	must.Equal(4, before)

	policy := models.NewEscalationPolicy(env.orgUID, "Nested policy")
	must.NoError(svc.CreateEscalationPolicy(ctx, policy))
	must.NoError(svc.UpdateCheckGroup(ctx, env.orgUID, env.root.UID,
		&models.CheckGroupUpdate{EscalationPolicyUID: &policy.UID}))

	after, err := svc.CountChecksInheritingOrgDefault(ctx, env.orgUID)
	must.NoError(err)
	must.Equal(1, after, "the root's policy covers its whole subtree, only the sibling inherits the default")

	must.NoError(svc.UpdateCheckGroup(ctx, env.orgUID, env.root.UID,
		&models.CheckGroupUpdate{ClearEscalationPolicyUID: true}))
}

func nestedMoveAndDelete(t *testing.T, fix *fixture, env *nestedGroupsEnv) {
	t.Helper()

	ctx := t.Context()
	must := require.New(t)
	svc := fix.svc

	parentOf := func(uid string) *string {
		group, err := svc.GetCheckGroup(ctx, env.orgUID, uid)
		must.NoError(err)

		return group.ParentUID
	}

	// Move the leaf under the sibling, then back to the top level.
	must.NoError(svc.UpdateCheckGroup(ctx, env.orgUID, env.leaf.UID, &models.CheckGroupUpdate{ParentUID: &env.other.UID}))
	must.Equal(env.other.UID, *parentOf(env.leaf.UID))

	must.NoError(svc.UpdateCheckGroup(ctx, env.orgUID, env.leaf.UID, &models.CheckGroupUpdate{ClearParentUID: true}))
	must.Nil(parentOf(env.leaf.UID))

	must.NoError(svc.UpdateCheckGroup(ctx, env.orgUID, env.leaf.UID, &models.CheckGroupUpdate{ParentUID: &env.child.UID}))

	// Deleting the middle group moves its sub-group up to its parent; its own
	// direct check becomes ungrouped, the sub-group's check keeps its group.
	must.NoError(svc.DeleteCheckGroup(ctx, env.child.UID))
	must.Equal(env.root.UID, *parentOf(env.leaf.UID))
	inChildAfter, err := svc.GetCheck(ctx, env.orgUID, env.inChild.UID)
	must.NoError(err)
	must.Nil(inChildAfter.CheckGroupUID, "the deleted group's check becomes ungrouped (issue #1504)")
	inLeafAfter, err := svc.GetCheck(ctx, env.orgUID, env.inLeaf.UID)
	must.NoError(err)
	must.NotNil(inLeafAfter.CheckGroupUID)
	must.Equal(env.leaf.UID, *inLeafAfter.CheckGroupUID)

	// Deleting a top-level group moves its sub-groups to the top level; its own
	// direct check becomes ungrouped, the moved sub-group's check keeps its group.
	must.NoError(svc.DeleteCheckGroup(ctx, env.root.UID))
	must.Nil(parentOf(env.leaf.UID))
	inRootAfter, err := svc.GetCheck(ctx, env.orgUID, env.inRoot.UID)
	must.NoError(err)
	must.Nil(inRootAfter.CheckGroupUID)
	inLeafAfter, err = svc.GetCheck(ctx, env.orgUID, env.inLeaf.UID)
	must.NoError(err)
	must.NotNil(inLeafAfter.CheckGroupUID)
	must.Equal(env.leaf.UID, *inLeafAfter.CheckGroupUID)
}
