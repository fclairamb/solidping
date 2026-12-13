package agentregistry

import "testing"

func TestIsRecentRelease(t *testing.T) {
	t.Parallel()

	cases := []struct {
		version, current string
		want             bool
	}{
		{"2.5.1", "2.5.0", true},
		{"2.4.0", "2.5.0", true},
		{"2.4-rc1", "2.5.0", true},
		{"2.3.9", "2.5.0", false},
		{"1.5.0", "2.5.0", false},
		{"2.6.0", "2.5.0", false},
		{"2.5.0", "", false},
		{"2.5.0", "abc.def", false},
		{"2", "2.5.0", false},
	}

	for _, tc := range cases {
		if got := isRecentRelease(tc.version, tc.current); got != tc.want {
			t.Errorf("isRecentRelease(%q, %q) = %v, want %v", tc.version, tc.current, got, tc.want)
		}
	}
}
