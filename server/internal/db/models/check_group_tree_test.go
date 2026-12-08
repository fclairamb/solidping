package models

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func treeGroup(uid, parent string) *CheckGroup {
	group := &CheckGroup{UID: uid}
	if parent != "" {
		group.ParentUID = &parent
	}

	return group
}

func TestCheckGroupTree(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	tree := NewCheckGroupTree([]*CheckGroup{
		treeGroup("root", ""),
		treeGroup("child", "root"),
		treeGroup("leaf", "child"),
		treeGroup("other", ""),
		treeGroup("orphan", "gone"),
	})

	r.Equal(1, tree.Depth("root"))
	r.Equal(2, tree.Depth("child"))
	r.Equal(3, tree.Depth("leaf"))
	r.Equal(1, tree.Depth("orphan"), "a parent outside the tree counts as top level")
	r.Equal(0, tree.Depth("unknown"))

	r.Equal(3, tree.Height("root"))
	r.Equal(2, tree.Height("child"))
	r.Equal(1, tree.Height("leaf"))
	r.Equal(0, tree.Height("unknown"))

	ancestors := tree.Ancestors("leaf")
	r.Len(ancestors, 3)
	r.Equal("leaf", ancestors[0].UID)
	r.Equal("child", ancestors[1].UID)
	r.Equal("root", ancestors[2].UID)

	r.True(tree.IsInSubtree("root", "leaf"))
	r.True(tree.IsInSubtree("leaf", "leaf"))
	r.False(tree.IsInSubtree("leaf", "root"))
	r.False(tree.IsInSubtree("other", "leaf"))

	r.Equal([]string{"child"}, tree.Children("root"))
}

func TestCheckGroupTreeCycle(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	tree := NewCheckGroupTree([]*CheckGroup{
		treeGroup("a", "b"),
		treeGroup("b", "a"),
	})

	r.Len(tree.Ancestors("a"), 2, "a cycle stops the walk instead of looping")
	r.Positive(tree.Height("a"))
}
