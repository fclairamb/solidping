package slack

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// TestChecksAddReplyEscapesTheURL: a URL holding `|` and `>` (url.Parse and
// the http checker accept both in a path) must not add mrkdwn of its own to
// the bot's reply. Positive control: a plain URL renders as before.
func TestChecksAddReplyEscapesTheURL(t *testing.T) {
	t.Parallel()

	h, svc, org := solidpingSetup(t)
	coverFakeSlack(t, svc)
	linkSlackMember(t, svc, org.UID, "alice@acme.com", "U-ALICE", models.MemberRoleUser)

	var got []string
	h.respond = func(msg *MessageResponse) error {
		for i := range msg.Blocks {
			if msg.Blocks[i].Text != nil {
				got = append(got, msg.Blocks[i].Text.Text)
			}
		}

		return nil
	}

	ev := &Event{TeamID: msgTeamID, Event: EventPayload{Channel: msgChannel, Ts: "1.1", User: "U-ALICE"}}

	add := func(url string) string {
		got = nil
		cmd := ParsedCommand{Command: "checks", Subcommand: "add", Args: []string{url}}
		require.NoError(t, h.handleMentionCommand(t.Context(), ev, &cmd))
		require.Len(t, got, 1)

		return got[0]
	}

	text := add("https://acme.com/a|<!channel>>x")
	require.Contains(t, text, "added")
	require.Equal(t, 1, strings.Count(text, "<"), "a single link: %s", text)
	require.Equal(t, 1, strings.Count(text, ">"), "a single link: %s", text)
	require.Equal(t, 1, strings.Count(text, "|"), "a single link: %s", text)
	require.NotContains(t, text, "<!")
	require.Contains(t, text, "<https://acme.com/a%7C&lt;!channel&gt;&gt;x|")

	plain := add("https://acme.com/health")
	require.Regexp(t, "^:white_check_mark: Check `[a-z0-9-]+` added for <https://acme.com/health\\|acme.com>$", plain)
}

func TestSlackLinkEscapesBothHalves(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	r.Equal("<https://acme.com/?a=1&amp;b=2|acme>", slackLink("https://acme.com/?a=1&b=2", "acme"))
	r.Equal("<https://acme.com/%7C&gt;|a &lt;!here&gt;>", slackLink("https://acme.com/|>", "a <!here>"))
}
