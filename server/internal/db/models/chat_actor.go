package models

// ChatActor identifies who acted from a chat integration (spec
// 2026-11-29-04): the SolidPing user the chat identity is linked to, plus the
// chat-side author recorded on the event for the audit trail.
type ChatActor struct {
	// UserUID is the linked SolidPing user. Empty when the chat user is not
	// linked, which every write refuses.
	UserUID       string
	SlackUserID   string
	SlackUsername string
	SlackTeamID   string
	// DiscordUserID, DiscordUsername and DiscordGuildID are the Discord-side
	// author of a Discord command (security finding BD2).
	DiscordUserID   string
	DiscordUsername string
	DiscordGuildID  string
	// TeamsUserID and TeamsTenantID are the Microsoft Teams-side author of a
	// Teams command (the sender's AAD object id, else its channel account id).
	TeamsUserID   string
	TeamsTenantID string
}
