package checkworker

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"
)

func clearProxyEnv(t *testing.T) {
	t.Helper()

	for _, name := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy"} {
		t.Setenv(name, "")
	}
}

func TestWarnIgnoredProxy(t *testing.T) {
	cases := []struct {
		name         string
		proxy        string
		allowPrivate bool
		wantWarning  bool
	}{
		{"enforcing with a proxy warns", "http://proxy.acme.com:3128", false, true},
		{"permissive with a proxy is silent", "http://proxy.acme.com:3128", true, false},
		{"enforcing without a proxy is silent", "", false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearProxyEnv(t)
			t.Setenv("HTTPS_PROXY", tc.proxy)

			var buf bytes.Buffer

			warnIgnoredProxy(tc.allowPrivate, slog.New(slog.NewTextHandler(&buf, nil)))

			if !tc.wantWarning {
				require.Empty(t, buf.String())

				return
			}

			require.Contains(t, buf.String(), "level=WARN")
			require.Contains(t, buf.String(), "SP_EGRESS_ALLOW_PRIVATE")
			require.NotContains(t, buf.String(), "proxy.acme.com", "the proxy URL may carry credentials")
		})
	}
}
