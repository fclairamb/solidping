package depgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMermaid(t *testing.T) {
	t.Parallel()

	nodes := []Node{
		{UID: "u-web", Slug: "web", Name: "Web", Status: "up", Enabled: true},
		{UID: "u-db", Slug: "db", Name: "Postgres", Status: "down", Enabled: true, OpenIncident: true},
		{UID: "u-api", Slug: "api", Name: "API", Status: "up", Enabled: true},
		{UID: "u-cache", Slug: "cache", Name: "Cache", Status: "up", Enabled: false},
	}
	edges := []Edge{
		{ParentUID: "u-api", ChildUID: "u-web", Kind: KindHard},
		{ParentUID: "u-db", ChildUID: "u-api", Kind: KindHard},
		{ParentUID: "u-cache", ChildUID: "u-api", Kind: KindSoft},
		{ParentUID: "u-gone", ChildUID: "u-api", Kind: KindHard},
	}

	tests := []struct {
		name string
		opts MermaidOptions
		want string
	}{
		{
			name: "structure only",
			want: `flowchart TD
  %% SolidPing check dependencies: each check sits below the checks it depends on.
  %% Solid arrow = hard dependency, dotted arrow = soft dependency.
  c_api["API"]
  c_cache["Cache"]
  c_db["Postgres"]
  c_web["Web"]
  c_api --> c_web
  c_cache -.-> c_api
  c_db --> c_api
`,
		},
		{
			name: "with status classes",
			opts: MermaidOptions{Status: true},
			want: `flowchart TD
  %% SolidPing check dependencies: each check sits below the checks it depends on.
  %% Solid arrow = hard dependency, dotted arrow = soft dependency.
  c_api["API"]
  c_cache["Cache"]
  c_db["Postgres"]
  c_web["Web"]
  c_api --> c_web
  c_cache -.-> c_api
  c_db --> c_api
  classDef down fill:#fee2e2,stroke:#dc2626,color:#7f1d1d
  class c_db down
  classDef incident stroke:#dc2626,stroke-width:3px
  class c_db incident
  classDef disabled fill:#f3f4f6,stroke:#9ca3af,color:#6b7280,stroke-dasharray:4 3
  class c_cache disabled
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, Mermaid(nodes, edges, tt.opts))
		})
	}
}

func TestMermaidIsDeterministic(t *testing.T) {
	t.Parallel()

	nodes := []Node{{UID: "1", Slug: "b"}, {UID: "2", Slug: "a"}, {UID: "3", Slug: "c"}}
	edges := []Edge{{ParentUID: "2", ChildUID: "1", Kind: KindHard}, {ParentUID: "1", ChildUID: "3", Kind: KindSoft}}
	reversedNodes := []Node{nodes[2], nodes[1], nodes[0]}
	reversedEdges := []Edge{edges[1], edges[0]}

	require.Equal(t, Mermaid(nodes, edges, MermaidOptions{}), Mermaid(reversedNodes, reversedEdges, MermaidOptions{}))
}

func TestMermaidIDsAndLabels(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		nodes    []Node
		contains []string
	}{
		{
			name:     "keywords and arrow letters are prefixed",
			nodes:    []Node{{UID: "1", Slug: "end", Name: "end"}, {UID: "2", Slug: "o", Name: "o"}},
			contains: []string{`c_end["end"]`, `c_o["o"]`},
		},
		{
			name:     "slugs that sanitize to the same id stay distinct",
			nodes:    []Node{{UID: "1", Slug: "a-b", Name: "one"}, {UID: "2", Slug: "a_b", Name: "two"}},
			contains: []string{`c_a_b["one"]`, `c_a_b_2["two"]`},
		},
		{
			name:     "quotes, angle brackets and hashes are escaped",
			nodes:    []Node{{UID: "1", Slug: "x", Name: `say "hi" <b> #1`}},
			contains: []string{`c_x["say #quot;hi#quot; #lt;b#gt; #35;1"]`},
		},
		{
			name:     "no name falls back to the slug, then the uid",
			nodes:    []Node{{UID: "1", Slug: "only-slug"}, {UID: "u-2"}},
			contains: []string{`c_only_slug["only-slug"]`, `c_u_2["u-2"]`},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := Mermaid(tt.nodes, nil, MermaidOptions{})
			for _, want := range tt.contains {
				require.Contains(t, out, want)
			}
		})
	}
}

func TestMermaidDegradedAndDisabledStatus(t *testing.T) {
	t.Parallel()

	nodes := []Node{
		{UID: "1", Slug: "slow", Status: "degraded", Enabled: true},
		// A disabled check is "disabled", whatever its last status said.
		{UID: "2", Slug: "off", Status: "down", Enabled: false},
	}
	out := Mermaid(nodes, nil, MermaidOptions{Status: true})

	require.Contains(t, out, "class c_slow degraded")
	require.Contains(t, out, "class c_off disabled")
	require.NotContains(t, out, "class c_off down")
}
