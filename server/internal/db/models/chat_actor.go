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
}
