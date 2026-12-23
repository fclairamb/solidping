package app

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestFindTelegramChatsRouteIsAdminOnly: the chat list names private chats,
// so it is refused below admin, over the real router.
func TestFindTelegramChatsRouteIsAdminOnly(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	bot := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if strings.HasSuffix(req.URL.Path, "/getMe") {
			_, _ = io.WriteString(w, `{"ok":true,"result":{"id":1,"is_bot":true,"username":"acme_alerts_bot"}}`)

			return
		}

		_, _ = io.WriteString(w, `{"ok":true,"result":[]}`)
	}))
	t.Cleanup(bot.Close)

	env := newMembersRouteEnv(t)
	env.server.config.Telegram.BaseURL = bot.URL

	path := "/api/v1/orgs/" + env.orgSlug + "/integrations/telegram-bot/find-chats"
	body := map[string]any{"settings": map[string]any{"bot_token": "123456789:AAfake-token-for-tests-0000000000000"}}

	for _, role := range []models.MemberRole{models.MemberRoleUser, models.MemberRoleViewer} {
		status, got := integrationRouteCall(t, env, http.MethodPost, path, env.jwts[role], body)
		r.Equal(http.StatusForbidden, status, "%s: %s", role, got)
	}

	status, got := integrationRouteCall(t, env, http.MethodPost, path, env.jwts[models.MemberRoleAdmin], body)
	r.Equal(http.StatusOK, status, got)
	r.Contains(got, `"success":true`)
}
