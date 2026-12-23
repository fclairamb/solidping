package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// recentUpdatesLimit is the most updates getUpdates hands over in one call.
const recentUpdatesLimit = 100

// RecentChat is a chat the bot recently heard from.
type RecentChat struct {
	// ID is a string: it goes straight into a chat_id setting.
	ID    string `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

// getUpdatesPayload is the wire shape of the getUpdates call RecentChats makes.
//
// It deliberately has neither `offset` (a positive one confirms updates, a
// negative one forgets the older ones, either way taking them from another
// program using the bot) nor `allowed_updates` (Telegram remembers it as a
// setting of the bot).
type getUpdatesPayload struct {
	Limit   int `json:"limit"`
	Timeout int `json:"timeout"`
}

// recentUpdate is the subset of an update getUpdates hands over that names a
// chat. It is separate from Update, the webhook's, which has no channel posts.
type recentUpdate struct {
	Message *IncomingMessage `json:"message"`
	//nolint:tagliatelle // Telegram's Bot API wire format uses snake_case.
	ChannelPost *IncomingMessage `json:"channel_post"`
	//nolint:tagliatelle // Telegram's Bot API wire format uses snake_case.
	MyChatMember *MyChatMemberUpdate `json:"my_chat_member"`
}

func (u *recentUpdate) chat() *Chat {
	switch {
	case u.Message != nil:
		return u.Message.Chat
	case u.ChannelPost != nil:
		return u.ChannelPost.Chat
	case u.MyChatMember != nil:
		return u.MyChatMember.Chat
	default:
		return nil
	}
}

// chatTitle is what a person recognizes a chat by.
func chatTitle(chat *Chat) string {
	if chat.Title != "" {
		return chat.Title
	}

	if name := strings.TrimSpace(chat.FirstName + " " + chat.LastName); name != "" {
		return name
	}

	return chat.Username
}

// RecentChats returns the distinct chats of the bot's pending updates, most
// recent first, without consuming them. A chat the bot left or was removed
// from is left out. It fails with a 409 APIError when the bot has a webhook or
// is polled by another program.
func (c *Client) RecentChats(ctx context.Context) ([]RecentChat, error) {
	raw, err := c.call(ctx, "getUpdates", getUpdatesPayload{Limit: recentUpdatesLimit})
	if err != nil {
		return nil, err
	}

	var updates []recentUpdate
	if unmarshalErr := json.Unmarshal(raw, &updates); unmarshalErr != nil {
		return nil, fmt.Errorf("parsing telegram getUpdates result: %w", unmarshalErr)
	}

	gone := goneChats(updates)
	chats := make([]RecentChat, 0)
	seen := map[int64]bool{}

	// Updates come oldest first.
	for _, update := range slices.Backward(updates) {
		chat := update.chat()
		if chat == nil || seen[chat.ID] || gone[chat.ID] {
			continue
		}

		seen[chat.ID] = true

		chats = append(chats, RecentChat{ID: ChatIDString(chat.ID), Type: chat.Type, Title: chatTitle(chat)})
	}

	return chats, nil
}

// goneChats lists the chats where the bot's latest known status is left or
// kicked. The membership update decides, not the order of the other updates:
// the "bot was removed" service message may come after it.
func goneChats(updates []recentUpdate) map[int64]bool {
	gone := map[int64]bool{}

	for i := range updates {
		member := updates[i].MyChatMember
		if member == nil || member.Chat == nil || member.NewChatMember == nil {
			continue
		}

		status := member.NewChatMember.Status
		gone[member.Chat.ID] = status == "left" || status == "kicked"
	}

	return gone
}
