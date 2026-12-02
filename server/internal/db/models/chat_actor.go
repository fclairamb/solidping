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
	// Author is the chat-side author of a Discord or Microsoft Teams command
	// (security finding BD2), recorded on the audit trail. Nil for Slack,
	// whose author lives in the Slack fields above. A pointer keeps ChatActor
	// small enough to pass by value.
	Author *ChatAuthor
}

// ChatAuthor is who typed a chat command, on the chat platform's side.
type ChatAuthor struct {
	// Platform is the integration type ("discord", "msteams-bot").
	Platform string
	// UserID is the platform's user id (a Discord snowflake, a Teams AAD
	// object id).
	UserID   string
	UserName string
	// WorkspaceID is the Discord guild or the Microsoft 365 tenant.
	WorkspaceID string
}

// AuditOrigin is the chat author as the audit payload records it, or nil.
func (a *ChatAuthor) AuditOrigin() JSONMap {
	if a == nil {
		return nil
	}

	return JSONMap{
		"platform":     a.Platform,
		"user_id":      a.UserID,
		"username":     a.UserName,
		"workspace_id": a.WorkspaceID,
	}
}
