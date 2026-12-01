package notifications

import "regexp"

var (
	// slackUserIDPattern is the shape of a Slack user id: `U` (or `W` for an
	// Enterprise Grid user) followed by upper-case letters and digits.
	slackUserIDPattern = regexp.MustCompile(`^[UW][A-Z0-9]{2,}$`)

	// discordUserIDPattern is the shape of a Discord user id: a snowflake,
	// a decimal unsigned 64-bit integer.
	discordUserIDPattern = regexp.MustCompile(`^[0-9]{1,20}$`)
)

// ValidSlackUserID reports whether id has the shape of a Slack user id, the
// only thing that may sit inside a `<@…>` mention of a Slack message.
func ValidSlackUserID(id string) bool {
	return slackUserIDPattern.MatchString(id)
}

// ValidDiscordUserID reports whether id has the shape of a Discord user id
// (a snowflake), the only thing that may sit inside a `<@…>` mention or the
// allowed_mentions list of a Discord message.
func ValidDiscordUserID(id string) bool {
	return discordUserIDPattern.MatchString(id)
}
