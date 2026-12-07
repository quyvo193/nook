package mcp

// tools_chat.go: the chat write tool (chat:write). The chat read tools are in tools_docs.go.

import (
	"context"
	"encoding/json"

	"github.com/coollabsio/orbit/server/internal/tokenapi"
)

type postMessageArgs struct {
	ConversationID string  `json:"conversation_id"`
	ThreadRootID   *string `json:"thread_root_id"`
	Body           string  `json:"body"`
}

func init() {
	register("post_message", func(ctx context.Context, api *tokenapi.Authorized, args map[string]json.RawMessage) (any, error) {
		var a postMessageArgs
		if err := decode(args, &a); err != nil {
			return nil, err
		}
		threadRootID, err := optionalID(a.ThreadRootID)
		if err != nil {
			return nil, err
		}
		conversationID, err := id1(a.ConversationID)
		if err != nil {
			return nil, err
		}
		return api.PostMessage(ctx, conversationID, threadRootID, a.Body)
	})
}
