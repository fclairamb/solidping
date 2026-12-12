package feedback

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/config"
)

func TestBaseURLFor(t *testing.T) {
	t.Parallel()

	svc := &Service{cfg: &config.Config{Server: config.ServerConfig{BaseURL: "https://solidping.acme.com"}}}

	tests := []struct {
		name      string
		reportURL string
		want      string
	}{
		{"https page", "https://status.acme.com/d/orgs/acme/checks?x=1", "https://status.acme.com"},
		{"http page", "http://localhost:4000/d/", "http://localhost:4000"},
		{"native app", "android-app://io.solidping.agent", "https://solidping.acme.com"},
		{"empty", "", "https://solidping.acme.com"},
		{"no host", "/d/orgs/acme", "https://solidping.acme.com"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, svc.baseURLFor(tt.reportURL))
		})
	}
}
