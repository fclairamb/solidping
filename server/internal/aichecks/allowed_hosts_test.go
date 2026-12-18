package aichecks_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/aichecks"
)

func TestSuggestAllowedHosts(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	script := `const t = http.post(env.BASE_URL + "/token", {});
const me = http.get("https://api.acme.com/me");
// http.get("https://commented.example/")
return { status: "up" };`
	env := map[string]string{
		"BASE_URL": "https://sso.acme.com/realms/main", "OTHER": "https://sso.acme.com", "REALM": "main",
	}

	r.Equal([]string{"api.acme.com", "env:BASE_URL"}, aichecks.SuggestAllowedHosts(script, env))
	r.Equal([]string{}, aichecks.SuggestAllowedHosts(`return { status: "up" };`, nil))
}
