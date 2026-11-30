package slack

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/db/models"
)

// ackFields returns the mrkdwn fields and the header of an acknowledged
// message.
func ackFields(t *testing.T, msg *MessageResponse) ([]Text, string) {
	t.Helper()
	require.Len(t, msg.Attachments, 1)

	var (
		fields []Text
		header string
	)

	for _, block := range msg.Attachments[0].Blocks {
		switch {
		case block.Type == BlockTypeHeader && block.Text != nil:
			header = block.Text.Text
		case block.Type == BlockTypeSection && len(block.Fields) > 0:
			fields = block.Fields
		}
	}

	return fields, header
}

// TestBuildAcknowledgedMessageEscapesMrkdwn: the ack rewrite must not undo the
// escaping of the alert it replaces. A check name, a failure reason and a URL
// carrying mrkdwn control sequences render as text in the mrkdwn fields; the
// plain_text header and the attachment fallback keep the raw values.
func TestBuildAcknowledgedMessageEscapesMrkdwn(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	name := "<https://acme.com|Open me> <!channel>"
	check := models.NewCheck("org", "api", "http")
	check.Name = &name
	check.Config = models.JSONMap{"url": "https://acme.com/?a=1&b=<!here>"}

	incident := models.NewIncident("org", check.UID, time.Now(), "down")
	incident.Details = models.JSONMap{"failure_reason": "certificate for <@U123> is invalid"}

	msg := buildAcknowledgedMessage(incident, check, "alice", time.Now())
	fields, header := ackFields(t, msg)
	r.Len(fields, 3)

	r.Equal("*Monitor:*\n&lt;https://acme.com|Open me&gt; &lt;!channel&gt;", fields[0].Text)
	r.Equal("*Cause:*\ncertificate for &lt;@U123&gt; is invalid", fields[1].Text)
	r.Equal("*Check:*\nGET `https://acme.com/?a=1&amp;b=&lt;!here&gt;`", fields[2].Text)

	for _, f := range fields {
		r.NotContains(f.Text, "<https://")
		r.NotContains(f.Text, "<!")
		r.NotContains(f.Text, "<@")
	}

	r.NotContains(msg.Text, "<", "the top-level text is rendered as mrkdwn")
	r.Contains(msg.Text, "&lt;!channel&gt;")
	r.Equal("Incident for "+name, header, "plain_text is not parsed, so it stays raw")
	r.Equal("Incident for "+name+" (acknowledged)", msg.Attachments[0].Fallback)
}

// TestBuildAcknowledgedMessagePlainValuesUnchanged is the positive control:
// plain values render as they are, and the acknowledging user is still bold.
func TestBuildAcknowledgedMessagePlainValuesUnchanged(t *testing.T) {
	t.Parallel()
	r := require.New(t)

	name := "API"
	check := models.NewCheck("org", "api", "http")
	check.Name = &name
	check.Config = models.JSONMap{"url": "https://acme.com/health", "method": "POST"}

	incident := models.NewIncident("org", check.UID, time.Now(), "down")
	incident.Details = models.JSONMap{"failure_reason": "timeout"}

	msg := buildAcknowledgedMessage(incident, check, "alice", time.Now())
	fields, header := ackFields(t, msg)

	r.Equal("*Monitor:*\nAPI", fields[0].Text)
	r.Equal("*Cause:*\ntimeout", fields[1].Text)
	r.Equal("*Check:*\nPOST `https://acme.com/health`", fields[2].Text)
	r.Equal("Incident for API", header)
	r.Equal("Incident for API (acknowledged)", msg.Text)

	ackNotice := false
	for _, block := range msg.Attachments[0].Blocks {
		if block.Text != nil && strings.Contains(block.Text.Text, "Acknowledged by *@alice*") {
			ackNotice = true
		}
	}
	r.True(ackNotice)
}
