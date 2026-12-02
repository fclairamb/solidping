package app

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRotateSealingKeyIsAdminOnly: asking an agent to rotate its sealing key
// is an org admin action (issue #1177 part B); a member gets 403.
func TestRotateSealingKeyIsAdminOnly(t *testing.T) {
	t.Parallel()

	env := newViewerEnv(t)

	status, _, _ := env.do(http.MethodPost,
		"/api/v1/orgs/"+env.org.Slug+"/agents/00000000-0000-0000-0000-000000000000/rotate-sealing-key",
		env.userToken)
	require.Equal(t, http.StatusForbidden, status)
}
