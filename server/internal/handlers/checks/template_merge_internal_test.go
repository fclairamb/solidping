package checks

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The three-way merge of a template update (spec 2026-12-17-31).

func TestMergeTemplate(t *testing.T) {
	t.Parallel()

	type obj = map[string]any

	tests := []struct {
		name               string
		base, theirs, ours obj
		want               obj
		conflicts          []TemplateConflict
	}{
		{
			name: "template unchanged keeps ours",
			base: obj{"url": "https://a"}, theirs: obj{"url": "https://a"}, ours: obj{"url": "https://mine"},
			want: obj{"url": "https://mine"},
		},
		{
			name: "template changed, check unchanged takes theirs",
			base: obj{"timeout": 5}, theirs: obj{"timeout": 10}, ours: obj{"timeout": 5},
			want: obj{"timeout": float64(10)},
		},
		{
			name: "both changed to the same value keeps it",
			base: obj{"timeout": 5}, theirs: obj{"timeout": 10}, ours: obj{"timeout": 10.0},
			want: obj{"timeout": float64(10)},
		},
		{
			name: "both changed to other values keeps ours and reports a conflict",
			base: obj{"timeout": 5}, theirs: obj{"timeout": 10}, ours: obj{"timeout": 20},
			want:      obj{"timeout": float64(20)},
			conflicts: []TemplateConflict{{Path: "config.timeout", Ours: "20", Theirs: "10"}},
		},
		{
			name: "a path removed by the template is removed",
			base: obj{"a": 1, "b": 2}, theirs: obj{"a": 1}, ours: obj{"a": 1, "b": 2},
			want: obj{"a": float64(1)},
		},
		{
			name: "a removed path the check changed is kept, as a conflict",
			base: obj{"b": 2}, theirs: obj{}, ours: obj{"b": 3},
			want:      obj{"b": float64(3)},
			conflicts: []TemplateConflict{{Path: "config.b", Ours: "3", Theirs: ""}},
		},
		{
			name: "a path added by the template is added",
			base: obj{"a": 1}, theirs: obj{"a": 1, "c": "new"}, ours: obj{"a": 1},
			want: obj{"a": float64(1), "c": "new"},
		},
		{
			name: "a path both added differently is a conflict",
			base: obj{}, theirs: obj{"c": "t"}, ours: obj{"c": "o"},
			want:      obj{"c": "o"},
			conflicts: []TemplateConflict{{Path: "config.c", Ours: `"o"`, Theirs: `"t"`}},
		},
		{
			name:   "nested objects are walked",
			base:   obj{"env": obj{"BASE_URL": "https://example", "REALM": "main"}},
			theirs: obj{"env": obj{"BASE_URL": "https://example", "REALM": "master", "NEW": "x"}},
			ours:   obj{"env": obj{"BASE_URL": "https://sso.acme.com", "REALM": "main"}},
			want:   obj{"env": obj{"BASE_URL": "https://sso.acme.com", "REALM": "master", "NEW": "x"}},
		},
		{
			name: "an object added on both sides is merged key by key",
			base: obj{}, theirs: obj{"h": obj{"a": "1", "b": "t"}}, ours: obj{"h": obj{"a": "1", "b": "o"}},
			want:      obj{"h": obj{"a": "1", "b": "o"}},
			conflicts: []TemplateConflict{{Path: "config.h.b", Ours: `"o"`, Theirs: `"t"`}},
		},
		{
			name: "arrays are leaves",
			base: obj{"codes": []any{200}}, theirs: obj{"codes": []any{200, 204}}, ours: obj{"codes": []any{200, 301}},
			want:      obj{"codes": []any{float64(200), float64(301)}},
			conflicts: []TemplateConflict{{Path: "config.codes", Ours: "[200,301]", Theirs: "[200,204]"}},
		},
		{
			name: "an object turned scalar is a leaf conflict",
			base: obj{"x": obj{"a": 1}}, theirs: obj{"x": "flat"}, ours: obj{"x": obj{"a": 2}},
			want:      obj{"x": obj{"a": float64(2)}},
			conflicts: []TemplateConflict{{Path: "config.x", Ours: `{"a":2}`, Theirs: `"flat"`}},
		},
		{
			name:   "secrets are never touched",
			base:   obj{"secrets": obj{"PASSWORD": ""}, "a": 1},
			theirs: obj{"secrets": obj{"PASSWORD": "leak"}, "a": 1},
			ours:   obj{"secrets": obj{"PASSWORD": "mine"}, "a": 1},
			want:   obj{"a": float64(1)},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			out := mergeTemplate(&templateMergeInput{
				Base: tc.base, Theirs: tc.theirs, Ours: tc.ours,
				BasePeriod: "00:01:00", TheirsPeriod: "00:01:00", OursPeriod: "00:01:00",
				Hidden: map[string]struct{}{"secrets": {}},
			})
			require.Equal(t, tc.want, out.Config)
			require.Equal(t, tc.conflicts, out.Conflicts)
			require.Equal(t, "00:01:00", out.Period)
		})
	}
}

func TestMergeTemplatePeriod(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	merge := func(base, theirs, ours string) templateMergeOutput {
		return mergeTemplate(&templateMergeInput{BasePeriod: base, TheirsPeriod: theirs, OursPeriod: ours})
	}

	r.Equal("00:05:00", merge("00:01:00", "00:05:00", "00:01:00").Period, "takes the template's")
	r.Equal("00:10:00", merge("00:01:00", "00:01:00", "00:10:00").Period, "keeps the check's")

	conflicting := merge("00:01:00", "00:05:00", "00:10:00")
	r.Equal("00:10:00", conflicting.Period)
	r.Equal([]TemplateConflict{{Path: "period", Ours: `"00:10:00"`, Theirs: `"00:05:00"`}}, conflicting.Conflicts)
	r.Empty(merge("", "", "").Config)
}

func TestForceTemplate(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	theirs := map[string]any{
		"url": "https://example", "timeout": 10, "script": "new",
		"env":     map[string]any{"BASE_URL": "https://example", "NEW": "x"},
		"secrets": map[string]any{"PASSWORD": ""},
	}
	ours := map[string]any{
		"url": "https://mine", "timeout": 5, "script": "old",
		"env":     map[string]any{"BASE_URL": "https://sso.acme.com", "OWN": "y"},
		"secrets": map[string]any{"PASSWORD": "kept"},
	}
	hidden := map[string]struct{}{"secrets": {}}

	// A JavaScript check's target is its env: the script and the rest are
	// the template's.
	r.Equal(map[string]any{
		"url": "https://example", "timeout": float64(10), "script": "new",
		"env": map[string]any{"BASE_URL": "https://sso.acme.com", "NEW": "x", "OWN": "y"},
	}, forceTemplate("js", theirs, ours, hidden))

	// An http check keeps its url.
	r.Equal("https://mine", forceTemplate("http", theirs, ours, hidden)["url"])

	// Another type keeps the target only: env is the template's.
	r.Equal(map[string]any{"BASE_URL": "https://example", "NEW": "x"},
		forceTemplate("http", theirs, ours, hidden)["env"])

	// A check with no env takes the template's as is.
	r.Equal(map[string]any{"BASE_URL": "https://example", "NEW": "x"},
		forceTemplate("js", theirs, map[string]any{}, hidden)["env"])
}

// TestForceTemplateKeepsTypeTargetFields checks a needs-review update keeps
// each type's own target fields, not only url/host/target.
func TestForceTemplateKeepsTypeTargetFields(t *testing.T) {
	t.Parallel()

	tests := []struct {
		checkType string
		theirs    map[string]any
		ours      map[string]any
		want      map[string]any
	}{
		{
			checkType: "kafka",
			theirs:    map[string]any{"brokers": []any{"kafka.example:9092"}, "topic": "new"},
			ours:      map[string]any{"brokers": []any{"kafka.acme.com:9092"}, "topic": "old"},
			want:      map[string]any{"brokers": []any{"kafka.acme.com:9092"}, "topic": "new"},
		},
		{
			checkType: "postgresql",
			theirs: map[string]any{
				"host": "db.example", "port": float64(5432), "database": "example", "query": "SELECT 2",
			},
			ours: map[string]any{
				"host": "db.acme.com", "port": float64(6432), "database": "acme", "query": "SELECT 1",
			},
			want: map[string]any{
				"host": "db.acme.com", "port": float64(6432), "database": "acme", "query": "SELECT 2",
			},
		},
		{
			checkType: "ssh",
			theirs:    map[string]any{"host": "ssh.example", "port": float64(22), "command": "new"},
			ours:      map[string]any{"host": "ssh.acme.com", "port": float64(2222), "command": "old"},
			want:      map[string]any{"host": "ssh.acme.com", "port": float64(2222), "command": "new"},
		},
		{
			checkType: "http",
			theirs:    map[string]any{"url": "https://example", "unix_socket": "/tmp/new", "method": "POST"},
			ours: map[string]any{
				"url": "https://acme.com", "unix_socket": "/tmp/mine", "tunnelCheckUid": "t1", "method": "GET",
			},
			want: map[string]any{
				"url": "https://acme.com", "unix_socket": "/tmp/mine", "tunnelCheckUid": "t1", "method": "POST",
			},
		},
		{
			// No declared target fields: the fallback list.
			checkType: "domain",
			theirs:    map[string]any{"domain": "example.com", "warningDays": float64(30)},
			ours:      map[string]any{"domain": "acme.com", "warningDays": float64(10)},
			want:      map[string]any{"domain": "acme.com", "warningDays": float64(30)},
		},
		{
			// A type unknown to this process: the fallback list too.
			checkType: "plugin-acme",
			theirs:    map[string]any{"target": "example", "mode": "new"},
			ours:      map[string]any{"target": "acme", "mode": "old"},
			want:      map[string]any{"target": "acme", "mode": "new"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.checkType, func(t *testing.T) {
			t.Parallel()

			require.Equal(t, tt.want, forceTemplate(tt.checkType, tt.theirs, tt.ours, nil))
		})
	}
}

func TestDiffTemplateConfig(t *testing.T) {
	t.Parallel()

	from := map[string]any{"a": 1.0, "env": map[string]any{"K": "v"}, "gone": true, "token": "${env:TOKEN}"}
	to := map[string]any{"a": 2.0, "env": map[string]any{"K": "w"}, "added": "x", "token": "${env:OTHER}"}

	require.Equal(t, []TemplateChange{
		{Path: "config.a", From: "1", To: "2"},
		{Path: "config.added", From: "", To: `"x"`},
		{Path: "config.env.K", From: `"v"`, To: `"w"`},
		{Path: "config.gone", From: "true", To: ""},
		{Path: "config.token", From: `"` + maskedValue + `"`, To: `"` + maskedValue + `"`},
	}, diffTemplateConfig("config", from, to))

	// A value JSON cannot encode is left as it came.
	bad := map[string]any{"f": func() {}}
	require.Equal(t, bad["f"] != nil, normalizedConfig(bad)["f"] != nil)
}
