package models

// CheckGroupTree indexes the live groups of one organization by UID, to answer
// depth and ancestry questions without a query per level. Groups are few per
// organization, so callers build it from ListCheckGroups.
type CheckGroupTree struct {
	byUID    map[string]*CheckGroup
	children map[string][]string
}

// NewCheckGroupTree builds the tree of the given groups. A ParentUID that names
// no group of the list is treated as top level.
func NewCheckGroupTree(groups []*CheckGroup) *CheckGroupTree {
	tree := &CheckGroupTree{
		byUID:    make(map[string]*CheckGroup, len(groups)),
		children: make(map[string][]string),
	}

	for _, group := range groups {
		tree.byUID[group.UID] = group
	}

	for _, group := range groups {
		if parent := tree.parentOf(group); parent != "" {
			tree.children[parent] = append(tree.children[parent], group.UID)
		}
	}

	return tree
}

// Get returns the group with this UID, or nil.
func (t *CheckGroupTree) Get(uid string) *CheckGroup {
	return t.byUID[uid]
}

func (t *CheckGroupTree) parentOf(group *CheckGroup) string {
	if group == nil || group.ParentUID == nil || *group.ParentUID == "" {
		return ""
	}

	if _, ok := t.byUID[*group.ParentUID]; !ok {
		return ""
	}

	return *group.ParentUID
}

// Ancestors returns the group itself followed by its ancestors, nearest first.
// An unknown UID returns nil. The walk stops on a cycle, which the service
// never lets the database hold, so a corrupt row cannot hang a caller.
func (t *CheckGroupTree) Ancestors(uid string) []*CheckGroup {
	var out []*CheckGroup

	seen := make(map[string]struct{})

	for group := t.byUID[uid]; group != nil; group = t.byUID[t.parentOf(group)] {
		if _, loop := seen[group.UID]; loop {
			break
		}

		seen[group.UID] = struct{}{}

		out = append(out, group)
	}

	return out
}

// Depth returns the level of a group: 1 at the top level, 0 for an unknown UID.
func (t *CheckGroupTree) Depth(uid string) int {
	return len(t.Ancestors(uid))
}

// IsInSubtree reports whether uid is root or one of its descendants.
func (t *CheckGroupTree) IsInSubtree(root, uid string) bool {
	for _, group := range t.Ancestors(uid) {
		if group.UID == root {
			return true
		}
	}

	return false
}

// Height returns how many levels the subtree of a group spans: 1 for a group
// without sub-groups, 0 for an unknown UID.
func (t *CheckGroupTree) Height(uid string) int {
	return t.height(uid, make(map[string]struct{}))
}

func (t *CheckGroupTree) height(uid string, seen map[string]struct{}) int {
	if _, ok := t.byUID[uid]; !ok {
		return 0
	}

	if _, loop := seen[uid]; loop {
		return 0
	}

	seen[uid] = struct{}{}

	deepest := 0

	for _, child := range t.children[uid] {
		if h := t.height(child, seen); h > deepest {
			deepest = h
		}
	}

	return deepest + 1
}

// Children returns the UIDs of the direct sub-groups of a group.
func (t *CheckGroupTree) Children(uid string) []string {
	return t.children[uid]
}
