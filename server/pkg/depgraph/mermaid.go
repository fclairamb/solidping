// Package depgraph renders the check dependency graph in text formats.
//
// It is shared by the server (GET /orgs/:org/dependencies?format=mermaid) and
// by the CLI (sp checks deps graph --format mermaid), so both print the same
// text. It has no dependency on the server's internals: the CLI links it.
package depgraph

import (
	"fmt"
	"sort"
	"strings"
)

// Edge kinds, as the API spells them.
const (
	KindHard = "hard"
	KindSoft = "soft"
)

// Node statuses that get a status class.
const (
	statusDown     = "down"
	statusDegraded = "degraded"
)

// Node is one check in the graph.
type Node struct {
	UID  string
	Slug string
	Name string
	// The fields below are only used when MermaidOptions.Status is set.
	Status       string
	Enabled      bool
	OpenIncident bool
}

// Edge is one dependency: Child depends on Parent.
type Edge struct {
	ParentUID string
	ChildUID  string
	Kind      string
}

// MermaidOptions tunes Mermaid rendering.
type MermaidOptions struct {
	// Status adds classDef/class lines for down, degraded, open-incident and
	// disabled checks. Off by default: text pasted into a README is a
	// snapshot, and a "down" node there would be wrong the next day.
	Status bool
}

// Mermaid renders the graph as a Mermaid flowchart, top to bottom, with each
// check below the checks it depends on (the dashboard's orientation). Hard
// edges are solid arrows (-->), soft edges dotted ones (-.->). Output is
// deterministic: nodes are sorted by slug, edges by parent then child slug.
func Mermaid(nodes []Node, edges []Edge, opts MermaidOptions) string {
	sorted := make([]Node, len(nodes))
	copy(sorted, nodes)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Slug != sorted[j].Slug {
			return sorted[i].Slug < sorted[j].Slug
		}

		return sorted[i].UID < sorted[j].UID
	})

	ids := make(map[string]string, len(sorted))
	used := make(map[string]bool, len(sorted))
	for i := range sorted {
		ids[sorted[i].UID] = uniqueID(nodeID(&sorted[i]), used)
	}

	var out strings.Builder
	out.WriteString("flowchart TD\n")
	out.WriteString("  %% SolidPing check dependencies: each check sits below the checks it depends on.\n")
	out.WriteString("  %% Solid arrow = hard dependency, dotted arrow = soft dependency.\n")

	for i := range sorted {
		fmt.Fprintf(&out, "  %s[\"%s\"]\n", ids[sorted[i].UID], escapeLabel(label(&sorted[i])))
	}

	type line struct{ parent, child, text string }
	lines := make([]line, 0, len(edges))
	for i := range edges {
		parent, okParent := ids[edges[i].ParentUID]
		child, okChild := ids[edges[i].ChildUID]
		if !okParent || !okChild {
			// A dependency row can outlive a deleted check.
			continue
		}
		arrow := "-->"
		if edges[i].Kind == KindSoft {
			arrow = "-.->"
		}
		lines = append(lines, line{parent, child, fmt.Sprintf("  %s %s %s\n", parent, arrow, child)})
	}
	sort.SliceStable(lines, func(i, j int) bool {
		if lines[i].parent != lines[j].parent {
			return lines[i].parent < lines[j].parent
		}
		if lines[i].child != lines[j].child {
			return lines[i].child < lines[j].child
		}

		return lines[i].text < lines[j].text
	})
	for i := range lines {
		out.WriteString(lines[i].text)
	}

	if opts.Status {
		writeStatusClasses(&out, sorted, ids)
	}

	return out.String()
}

func writeStatusClasses(out *strings.Builder, nodes []Node, ids map[string]string) {
	classes := []struct {
		name  string
		style string
		match func(*Node) bool
	}{
		{"down", "fill:#fee2e2,stroke:#dc2626,color:#7f1d1d", func(n *Node) bool {
			return n.Enabled && n.Status == statusDown
		}},
		{"degraded", "fill:#fef3c7,stroke:#d97706,color:#78350f", func(n *Node) bool {
			return n.Enabled && n.Status == statusDegraded
		}},
		{"incident", "stroke:#dc2626,stroke-width:3px", func(n *Node) bool {
			return n.OpenIncident
		}},
		{"disabled", "fill:#f3f4f6,stroke:#9ca3af,color:#6b7280,stroke-dasharray:4 3", func(n *Node) bool {
			return !n.Enabled
		}},
	}

	for ci := range classes {
		class := &classes[ci]
		var members []string
		for i := range nodes {
			if class.match(&nodes[i]) {
				members = append(members, ids[nodes[i].UID])
			}
		}
		if len(members) == 0 {
			continue
		}
		fmt.Fprintf(out, "  classDef %s %s\n", class.name, class.style)
		fmt.Fprintf(out, "  class %s %s\n", strings.Join(members, ","), class.name)
	}
}

func label(n *Node) string {
	switch {
	case n.Name != "":
		return n.Name
	case n.Slug != "":
		return n.Slug
	default:
		return n.UID
	}
}

// nodeID turns a slug into a Mermaid node id. The "c_" prefix keeps ids clear
// of Mermaid keywords (end, graph, style...) and of the "o"/"x" letters that
// would otherwise read as circle/cross arrow heads.
func nodeID(n *Node) string {
	source := n.Slug
	if source == "" {
		source = n.UID
	}

	var id strings.Builder
	id.WriteString("c_")
	for _, r := range source {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			id.WriteRune(r)
		default:
			id.WriteRune('_')
		}
	}

	return id.String()
}

// uniqueID suffixes an id until it is free: two slugs can sanitize to the
// same id ("a-b" and "a_b").
func uniqueID(id string, used map[string]bool) string {
	candidate := id
	for i := 2; used[candidate]; i++ {
		candidate = fmt.Sprintf("%s_%d", id, i)
	}
	used[candidate] = true

	return candidate
}

// escapeLabel makes a check name safe inside a quoted Mermaid label, using
// Mermaid's entity codes. "#" goes first so the entities are not re-escaped.
func escapeLabel(text string) string {
	return strings.NewReplacer(
		"#", "#35;",
		`"`, "#quot;",
		"<", "#lt;",
		">", "#gt;",
		"\n", " ",
		"\r", " ",
	).Replace(text)
}
