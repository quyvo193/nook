package publicapi

// Chat reads (chat:read): conversations, messages, threads and search. One write (chat:write): posting a
// message as a bot named after the credential. A bot without a member behind it uses a chat webhook.

import (
	"github.com/coollabsio/orbit/server/internal/apitokens"
	"github.com/coollabsio/orbit/server/internal/chat"
	"github.com/coollabsio/orbit/server/internal/httpx"
	"github.com/coollabsio/orbit/server/internal/platform/id"
)

func init() {
	areas = append(areas, func(h *routes, r *httpx.Router) {
		h.handle(r, "GET "+ws+"/chat/conversations", h.conversations)
		h.handle(r, "GET "+ws+"/chat/conversations/{conversation_id}/messages", h.messages)
		h.handle(r, "POST "+ws+"/chat/conversations/{conversation_id}/messages", h.postMessage)
		h.handle(r, "GET "+ws+"/chat/threads/{message_id}", h.thread)
		h.handle(r, "GET "+ws+"/chat/search", h.searchMessages)
	})
}

type messagesQuery struct {
	Before *id.ID  `json:"before"`
	Limit  *uint64 `json:"limit"`
}

// postMessageBody is PublicPostChatMessageBody.
type postMessageBody struct {
	// Markdown, with the mention tokens of chat (`<@user id>`, `<#conversation id>`, `<!channel>`, `<!here>`).
	Body string `json:"body"`
	// The root message of the thread to reply in; without it the message is a root message.
	ThreadRootID *id.ID `json:"thread_root_id"`
}

type chatSearchQuery struct {
	Q              string `json:"q" default:""`
	ConversationID *id.ID `json:"conversation_id"`
	AuthorID       *id.ID `json:"author_id"`
	HasFile        bool   `json:"has_file" default:""`
	Cursor         *id.ID `json:"cursor"`
}

func (h *routes) conversations(c *httpx.Ctx, p *apitokens.Principal) error {
	a, err := h.api.Authorize(c.Context(), p, apitokens.ChatRead, c.RequestID())
	if err != nil {
		return err
	}
	items, err := a.Conversations(c.Context())
	if err != nil {
		return err
	}
	return c.OK(List[chat.ConversationRecord]{Items: nonNil(items)})
}

func (h *routes) messages(c *httpx.Ctx, p *apitokens.Principal) error {
	conversation, err := pathID(c, "conversation_id")
	if err != nil {
		return err
	}
	var q messagesQuery
	if err := h.query(c, p, apitokens.ChatRead, &q); err != nil {
		return err
	}
	a, err := h.api.Authorize(c.Context(), p, apitokens.ChatRead, c.RequestID())
	if err != nil {
		return err
	}
	page, err := a.Messages(c.Context(), conversation, q.Before, limitOf(q.Limit))
	if err != nil {
		return err
	}
	return c.OK(page)
}

func (h *routes) thread(c *httpx.Ctx, p *apitokens.Principal) error {
	message, err := pathID(c, "message_id")
	if err != nil {
		return err
	}
	var q messagesQuery
	if err := h.query(c, p, apitokens.ChatRead, &q); err != nil {
		return err
	}
	a, err := h.api.Authorize(c.Context(), p, apitokens.ChatRead, c.RequestID())
	if err != nil {
		return err
	}
	page, err := a.Thread(c.Context(), message, q.Before, limitOf(q.Limit))
	if err != nil {
		return err
	}
	return c.OK(page)
}

func (h *routes) searchMessages(c *httpx.Ctx, p *apitokens.Principal) error {
	var q chatSearchQuery
	if err := h.query(c, p, apitokens.ChatRead, &q); err != nil {
		return err
	}
	a, err := h.api.Authorize(c.Context(), p, apitokens.ChatRead, c.RequestID())
	if err != nil {
		return err
	}
	page, err := a.SearchMessages(c.Context(), chat.SearchInput{Query: q.Q, ConversationID: q.ConversationID,
		AuthorID: q.AuthorID, HasFile: q.HasFile, Cursor: q.Cursor})
	if err != nil {
		return err
	}
	return c.OK(page)
}

func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}

func (h *routes) postMessage(c *httpx.Ctx, p *apitokens.Principal) error {
	conversation, err := pathID(c, "conversation_id")
	if err != nil {
		return err
	}
	var body postMessageBody
	if err := h.body(c, p, apitokens.ChatWrite, &body); err != nil {
		return err
	}
	a, err := h.api.Authorize(c.Context(), p, apitokens.ChatWrite, c.RequestID())
	if err != nil {
		return err
	}
	message, err := a.PostMessage(c.Context(), conversation, body.ThreadRootID, body.Body)
	if err != nil {
		return err
	}
	return c.Created(message)
}
