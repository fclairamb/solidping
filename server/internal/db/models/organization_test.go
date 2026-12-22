package models

import "testing"

func TestOrganizationDisplayName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		org  Organization
		want string
	}{
		{name: "named", org: Organization{Slug: "acmetech", Name: "Acme"}, want: "Acme"},
		{name: "unnamed falls back to slug", org: Organization{Slug: "default"}, want: "default"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := tt.org.DisplayName(); got != tt.want {
				t.Errorf("DisplayName() = %q, want %q", got, tt.want)
			}
		})
	}
}
