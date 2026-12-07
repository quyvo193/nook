package tokenapi

// Chat: conversations, messages, threads and search to read (chat:read), and posting a message as a bot named
// after the credential (chat:write).

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/coollabsio/orbit/server/internal/access"
	"github.com/coollabsio/orbit/server/internal/apitokens"
	"github.com/coollabsio/orbit/server/internal/chat"
	"github.com/coollabsio/orbit/server/internal/platform/id"
)

// hiddenChat is hidden_chat: chat refusals read as not available; a failing database stays an error.
func hiddenChat(err error) error {
	if err == nil {
		return nil
	}
	var forbidden *chat.ForbiddenError
	var conflict *chat.ConflictError
	var field *chat.InvalidError
	var tooLong *chat.TooLongError
	for _, known := range []error{chat.ErrNotFound, chat.ErrEmojiNameTaken, chat.ErrEmojiLimit, chat.ErrStickerNameTaken,
		chat.ErrStickerLimit, access.ErrNotFound, access.ErrForbidden} {
		if errors.Is(err, known) {
			return ErrNotAvailable
		}
	}
	if errors.As(err, &forbidden) || errors.As(err, &conflict) || errors.As(err, &field) || errors.As(err, &tooLong) {
		return ErrNotAvailable
	}
	return err
}

func (a *Authorized) chatStore() *chat.Store {
	store := chat.NewStore(a.api.db)
	if a.api.uploads != nil {
		store = store.WithUploads(a.api.uploads)
	}
	return store
}

func (a *Authorized) Conversations(ctx context.Context) ([]chat.ConversationRecord, error) {
	if err := a.content(apitokens.ChatRead); err != nil {
		return nil, err
	}
	p := a.principal
	list, err := a.chatStore().ListConversations(ctx, p.WorkspaceID, p.ActorID)
	return list, hiddenChat(err)
}

// messageCursor is message_cursor: a limit of 1 to 100.
func messageCursor(before *id.ID, limit *int) (chat.MessageCursor, error) {
	cursor := chat.MessageCursor{Before: before}
	if limit != nil {
		if *limit < 1 || *limit > 100 {
			return cursor, invalid("Invalid limit")
		}
		n := uint64(*limit)
		cursor.Limit = &n
	}
	return cursor, nil
}

func (a *Authorized) Messages(ctx context.Context, conversationID id.ID, before *id.ID, limit *int) (chat.MessagePage, error) {
	if err := a.content(apitokens.ChatRead); err != nil {
		return chat.MessagePage{}, err
	}
	cursor, err := messageCursor(before, limit)
	if err != nil {
		return chat.MessagePage{}, err
	}
	p := a.principal
	page, err := a.chatStore().ListMessages(ctx, p.WorkspaceID, p.ActorID, conversationID, cursor)
	return page, hiddenChat(err)
}

func (a *Authorized) Thread(ctx context.Context, messageID id.ID, before *id.ID, limit *int) (chat.ThreadPage, error) {
	if err := a.content(apitokens.ChatRead); err != nil {
		return chat.ThreadPage{}, err
	}
	cursor, err := messageCursor(before, limit)
	if err != nil {
		return chat.ThreadPage{}, err
	}
	p := a.principal
	page, err := a.chatStore().GetThread(ctx, p.WorkspaceID, p.ActorID, messageID, cursor)
	return page, hiddenChat(err)
}

func (a *Authorized) SearchMessages(ctx context.Context, input chat.SearchInput) (chat.SearchPage, error) {
	if err := a.content(apitokens.ChatRead); err != nil {
		return chat.SearchPage{}, err
	}
	if utf8.RuneCountInString(input.Query) > 500 {
		return chat.SearchPage{}, invalid("Invalid query length")
	}
	p := a.principal
	page, err := a.chatStore().SearchMessages(ctx, p.WorkspaceID, p.ActorID, input)
	return page, hiddenChat(err)
}

// chatWriteErr is the error of a chat write as the credential's caller sees it: a hidden or missing conversation
// reads as not available, and a refusal the caller can act on (not a member, an archived channel, a body that is
// too long) keeps its reason.
func chatWriteErr(err error) error {
	if err == nil {
		return nil
	}
	var refused *chat.ForbiddenError
	var field *chat.InvalidError
	var tooLong *chat.TooLongError
	switch {
	case errors.Is(err, chat.ErrNotFound), errors.Is(err, access.ErrNotFound), errors.Is(err, access.ErrForbidden):
		return ErrNotAvailable
	case errors.As(err, &refused):
		return &ForbiddenError{Message: refused.Detail}
	case errors.As(err, &tooLong):
		return invalid(fmt.Sprintf("The message is longer than %d characters", tooLong.Max))
	case errors.As(err, &field):
		return invalid("Invalid " + field.Field)
	}
	return err
}

// agentName is the bot name of the credential's messages: the name of the API token, or of the OAuth client of
// the grant. The caller cannot set it, so a message always shows which credential posted it.
func (a *Authorized) agentName(ctx context.Context) (string, error) {
	p := a.principal
	var name string
	err := a.api.db.Pool().QueryRowContext(ctx,
		"SELECT name FROM api_tokens WHERE id = $1 AND workspace_id = $2", p.TokenID, p.WorkspaceID).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		err = a.api.db.Pool().QueryRowContext(ctx,
			"SELECT c.name FROM oauth_grants g JOIN oauth_clients c ON c.id = g.client_id "+
				"WHERE g.id = $1 AND g.workspace_id = $2", p.TokenID, p.WorkspaceID).Scan(&name)
	}
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if name = strings.TrimSpace(name); name == "" {
		name = "Agent"
	}
	return name, nil
}

// PostMessage posts Markdown into a channel that the credential's member is in, or as a reply in one of its
// threads (thread_root_id). The message is a bot message with the credential's name: it never shows as written
// by the member. Direct messages are refused.
func (a *Authorized) PostMessage(ctx context.Context, conversationID id.ID, threadRootID *id.ID, body string) (chat.MessageRecord, error) {
	if err := a.content(apitokens.ChatWrite); err != nil {
		return chat.MessageRecord{}, err
	}
	name, err := a.agentName(ctx)
	if err != nil {
		return chat.MessageRecord{}, err
	}
	p := a.principal
	message, err := a.chatStore().SendAsAgent(ctx, p.WorkspaceID,
		chat.AgentSender{CredentialID: p.TokenID, ActorID: p.ActorID, Name: name},
		chat.AgentPost{ConversationID: conversationID, ThreadRootID: threadRootID, Body: body})
	if err != nil {
		return chat.MessageRecord{}, chatWriteErr(err)
	}
	return *message, nil
}
