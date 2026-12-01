package notifications

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidMentionIDs(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	for _, id := range []string{"U0123ABCD", "W012AB", "UADAM01"} {
		r.True(ValidSlackUserID(id), id)
	}

	for _, id := range []string{"", "U", "U1", "u0123", "U1>", "<!channel>", "U-ADAM", "C0123ABCD", "U12 3"} {
		r.False(ValidSlackUserID(id), id)
	}

	for _, id := range []string{"1", "123456789012345678", "12345678901234567890"} {
		r.True(ValidDiscordUserID(id), id)
	}

	for _, id := range []string{"", "abc", "123>", "<@&1>", "123456789012345678901", "-1"} {
		r.False(ValidDiscordUserID(id), id)
	}
}

// TestRenderMentionsEscapesStoredValues: a stored id that is not a Slack user
// id and a self-chosen name carrying mrkdwn cannot add a broadcast or a link.
func TestRenderMentionsEscapesStoredValues(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	text := renderMentions([]MentionTarget{
		{UserUID: "u1", DisplayName: "Mallory", ExternalID: "U1> <!channel> <https://evil.example|login"},
		{UserUID: "u2", DisplayName: "Eve <!here> <https://evil.example|click>"},
	})

	r.NotContains(text, "<!")
	r.NotContains(text, "<http")
	r.NotContains(text, "<@")
	r.Equal("On call: Mallory, Eve &lt;!here&gt; &lt;https://evil.example|click&gt;", text)

	// Positive control: a well-formed id still pings.
	r.Equal("On call: <@U0123ABCD>", renderMentions([]MentionTarget{
		{UserUID: "u3", DisplayName: "Adam", ExternalID: "U0123ABCD"},
	}))
}

// TestRenderDiscordMentionsEscapesStoredValues: a markdown link in a name
// renders literally, and a malformed id neither pings nor reaches the
// allowed_mentions list (Discord refuses the whole message for one bad id).
func TestRenderDiscordMentionsEscapesStoredValues(t *testing.T) {
	t.Parallel()

	r := require.New(t)

	text, ids := renderDiscordMentions([]MentionTarget{
		{UserUID: "u1", DisplayName: "mallory", ExternalID: "1>[x](https://evil.example)"},
		{UserUID: "u2", DisplayName: "[click](https://evil.example)"},
		{UserUID: "u3", DisplayName: "adam", ExternalID: "123456789012345678"},
	})

	r.Equal([]string{"123456789012345678"}, ids)
	r.NotContains(text, "[click](")
	r.NotContains(text, "<@1>")
	r.Contains(text, `\[click\](https://evil.example)`)
	r.Contains(text, "mallory")
	// Positive control: the well-formed id pings.
	r.Contains(text, "<@123456789012345678>")
	r.Equal(1, strings.Count(text, "<@"))
}
