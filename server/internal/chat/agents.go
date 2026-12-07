package chat

// agents.go posts messages for an AI agent that holds an API token or an OAuth grant with chat:write
// (PostAsAgent and SendAsAgent). The message is a bot message named after the credential, so an agent never
// writes with the identity of the member who made the credential.

import (
	"context"
	"strings"

	"github.com/coollabsio/orbit/server/internal/live"
	"github.com/coollabsio/orbit/server/internal/platform/id"
	"github.com/coollabsio/orbit/server/internal/platform/timestamp"
)

// AgentSender is the credential an agent posts with.
type AgentSender struct {
	// CredentialID is the API token or the OAuth grant. A message stores it where an incoming webhook stores its
	// own id (chat_messages.webhook_id), so the message is a bot message and counts as unread for every member.
	CredentialID id.ID
	// ActorID is the member whose access the post is checked with: it is stored as the message's author_id, as
	// the creator of a webhook is, but the message shows Name.
	ActorID id.ID
	// Name is the credential's name: the bot name of the message. The agent cannot choose another one.
	Name string
}

// AgentPost is what an agent posts: Markdown text into a channel, or as a reply in one of its threads.
type AgentPost struct {
	ConversationID id.ID
	// The root of the thread to reply in; nil posts a root message.
	ThreadRootID *id.ID
	Body         string
}

// PostAsAgent posts a message for an agent into a channel that its actor is a member of, never into a DM. A
// body over the instance limit is refused (TooLongError), not cut: the agent can shorten it. As with an
// integration's post, the message is unread for every member and makes no inbox notification.
func (s *Store) PostAsAgent(ctx context.Context, workspaceID id.ID, sender AgentSender, post AgentPost) (*Written[MessageRecord], error) {
	maxChars, err := s.MessageMaxChars(ctx)
	if err != nil {
		return nil, err
	}
	body, err := cleanBody(post.Body, false, maxChars)
	if err != nil {
		return nil, err
	}
	name, err := cleanBotName(cut(trimSpace(sender.Name), botNameMaxChars), "name")
	if err != nil {
		return nil, err
	}
	bot := BotRecord{WebhookID: sender.CredentialID, Name: name}
	now := timestamp.Now()
	tx, err := s.db.WorkspaceTransaction(ctx, workspaceID.String())
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	a, err := loadAccess(ctx, tx, workspaceID, sender.ActorID, post.ConversationID)
	if err != nil {
		return nil, err
	}
	c := a.conversation
	if c.Kind == KindDm {
		return nil, forbidden("Agents post in channels only, not in direct messages.")
	}
	if _, err := a.requireMember(); err != nil {
		return nil, err
	}
	if err := a.requireOpen(); err != nil {
		return nil, err
	}
	conversationID := c.ID
	var root *MessageRecord
	if post.ThreadRootID != nil {
		root, err = s.loadMessage(ctx, tx, *post.ThreadRootID)
		if err != nil {
			return nil, err
		}
		if root == nil || root.ConversationID != conversationID || root.ThreadRootID != nil ||
			root.Kind != KindMessage {
			return nil, invalid("thread_root_id")
		}
	}
	// @channel and @here do nothing in a thread.
	broadcast := func(token string) bool { return root == nil && strings.Contains(body, token) }
	var rootID *id.ID
	if root != nil {
		rootID = &root.ID
	}
	message, err := s.insertMessage(ctx, tx, newMessage{
		conversationID: conversationID,
		threadRootID:   rootID,
		kind:           KindMessage,
		authorID:       sender.ActorID,
		body:           body,
		mentionChannel: broadcast("<!channel>"),
		mentionHere:    broadcast("<!here>"),
		bot:            &bot,
		now:            now,
	})
	if err != nil {
		return nil, err
	}
	mentioned, err := s.membersAmong(ctx, tx, conversationID, message.Mentions.UserIDs, message.senderID())
	if err != nil {
		return nil, err
	}
	if err := s.insertMentionRows(ctx, tx, message, mentioned); err != nil {
		return nil, err
	}
	if err := s.adjustMentions(ctx, tx, message, mentioned, 1); err != nil {
		return nil, err
	}
	e := &events{}
	e.conversation(conversationID, MessageCreated{Message: *message})
	if root != nil {
		e.replied = &root.ID
		if err := s.afterReply(ctx, tx, c, root, message, mentioned); err != nil {
			return nil, err
		}
		updated, err := s.loadMessage(ctx, tx, root.ID)
		if err != nil {
			return nil, err
		}
		if updated == nil {
			return nil, ErrNotFound
		}
		e.conversation(conversationID, MessageUpdated{Message: *updated})
	} else {
		if _, err := tx.ExecContext(ctx,
			"UPDATE chat_conversations SET message_count = message_count + 1, last_message_at = $1 WHERE id = $2",
			now, conversationID); err != nil {
			return nil, err
		}
		if message.Mentions.Channel || message.Mentions.Here {
			if err := adjustBroadcast(ctx, tx, message, 1); err != nil {
				return nil, err
			}
		}
		e.counted = &conversationID
	}
	return finish(ctx, tx, e, *message)
}

// SendAsAgent is PostAsAgent for a caller outside the chat routes (the token API behind MCP and the public REST
// API): it also sends the events to the live sockets, in commit order, and the push notifications. The agent is
// no member, so the states of every connected member are refreshed, those of its actor too.
func (s *Store) SendAsAgent(ctx context.Context, workspaceID id.ID, sender AgentSender, post AgentPost) (*MessageRecord, error) {
	h := &routes{store: s, hub: live.Of(s.db)}
	written, _, err := publish(ctx, h, workspaceID, sender.CredentialID,
		func(ctx context.Context) (*Written[MessageRecord], error) {
			return s.PostAsAgent(ctx, workspaceID, sender, post)
		})
	if err != nil {
		return nil, err
	}
	PushChatMessage(s.db, &written.Value)
	return &written.Value, nil
}
