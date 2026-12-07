package mcp_test

// The chat write tool (chat:write) on SQLite and Postgres: an agent posts as a bot named after its credential, in
// the channels of its member only.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/coollabsio/orbit/server/internal/apitokens"
	"github.com/coollabsio/orbit/server/internal/chat"
	"github.com/coollabsio/orbit/server/internal/platform/id"
	"github.com/coollabsio/orbit/server/internal/platform/timestamp"
	"github.com/coollabsio/orbit/server/internal/testdb"
)

// chatToken issues a token of the owner with a name, which is the bot name of its messages.
func (f *fixture) chatToken(name string, scopes ...apitokens.Scope) apitokens.Issued {
	f.t.Helper()
	issued, err := f.tokens.Create(context.Background(), f.workspaceID, f.ownerID, name, apitokens.Projects{}, scopes,
		false, nil, "test", timestamp.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	return issued
}

// channel creates a channel as creator, with the other members.
func (f *fixture) channel(creator id.ID, name string, kind chat.ConversationKind, members ...id.ID) id.ID {
	f.t.Helper()
	written, err := chat.NewStore(f.database).CreateChannel(context.Background(), f.workspaceID, creator,
		chat.ChannelCreate{Name: name, Kind: kind, MemberIDs: members})
	if err != nil {
		f.t.Fatal(err)
	}
	return written.Value.ID
}

func (f *fixture) member(email string) id.ID {
	f.t.Helper()
	userID := testdb.User(f.t, f.database, email)
	testdb.Member(f.t, f.database, f.workspaceID, userID, "member")
	return userID
}

// unread is the user's unread count in the conversation.
func (f *fixture) unread(userID, conversationID id.ID) int64 {
	f.t.Helper()
	states, err := chat.NewStore(f.database).ListStates(context.Background(), f.workspaceID, userID)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, state := range states {
		if state.ConversationID == conversationID {
			return state.UnreadCount
		}
	}
	return 0
}

// listedTools is the names of tools/list for the token.
func (f *fixture) listedTools(token string) map[string]bool {
	f.t.Helper()
	_, body := f.post(token, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	result, _ := body["result"].(map[string]any)
	names := map[string]bool{}
	for _, tool := range result["tools"].([]any) {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	return names
}

func TestChatWriteIsItsOwnScopeAndIncludesChatRead(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *fixture) {
		reader := f.chatToken("Reader", apitokens.ChatRead).Token
		writer := f.chatToken("Writer", apitokens.ChatWrite).Token
		channel := f.channel(f.ownerID, "general-talk", chat.KindPublic)

		if tools := f.listedTools(reader); tools["post_message"] || !tools["list_messages"] {
			t.Errorf("chat:read lists post_message=%v list_messages=%v", tools["post_message"], tools["list_messages"])
		}
		if tools := f.listedTools(writer); !tools["post_message"] || !tools["list_messages"] {
			t.Errorf("chat:write lists post_message=%v list_messages=%v", tools["post_message"], tools["list_messages"])
		}
		if got := f.call(reader, "post_message", map[string]any{"conversation_id": channel, "body": "hi"}); got.error != "Connection lacks the required permission" {
			t.Errorf("chat:read token posts: %+v", got)
		}
		// chat:write alone reads too.
		f.ok(writer, "post_message", map[string]any{"conversation_id": channel, "body": "hi"})
		page := f.ok(writer, "list_messages", map[string]any{"conversation_id": channel})
		if items := page["items"].([]any); len(items) == 0 {
			t.Errorf("chat:write token reads no messages: %v", page)
		}
		if _, err := f.token(apitokens.Projects{}, true, apitokens.ChatWrite); err == nil {
			t.Error("a service account got chat:write")
		}
	})
}

func TestAnAgentPostsAsABotNamedAfterItsToken(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *fixture) {
		colleague := f.member("colleague@example.com")
		channel := f.channel(f.ownerID, "releases", chat.KindPrivate, colleague)
		issued := f.chatToken("Release bot", apitokens.ChatWrite)

		posted := f.ok(issued.Token, "post_message", map[string]any{"conversation_id": channel, "body": "  Version **1.2** is out  "})
		bot, _ := posted["bot"].(map[string]any)
		if bot == nil || bot["name"] != "Release bot" || bot["webhook_id"] != issued.ID.String() {
			t.Fatalf("the message is not a bot message of the token: %v", posted["bot"])
		}
		if posted["body"] != "Version **1.2** is out" || posted["author_id"] != f.ownerID.String() || posted["thread_root_id"] != nil {
			t.Errorf("posted: %v", posted)
		}
		// The post went to the live sockets: its event is in the workspace's numbered events.
		var frames int
		if err := f.database.Pool().QueryRowContext(context.Background(),
			"SELECT COUNT(*) FROM live_events WHERE workspace_id = $1 AND frame LIKE $2",
			f.workspaceID, "%"+posted["id"].(string)+"%").Scan(&frames); err != nil {
			t.Fatal(err)
		}
		if frames == 0 {
			t.Error("the post was not published to the live sockets")
		}
		// The agent is nobody's own message: it is unread for the token's member too.
		if got := f.unread(colleague, channel); got != 1 {
			t.Errorf("the colleague has %d unread", got)
		}
		if got := f.unread(f.ownerID, channel); got != 1 {
			t.Errorf("the token's member has %d unread", got)
		}
		// The stored message reads back as a bot message for a member.
		page, err := chat.NewStore(f.database).ListMessages(context.Background(), f.workspaceID, colleague, channel, chat.MessageCursor{})
		if err != nil {
			t.Fatal(err)
		}
		var found *chat.MessageRecord
		for i := range page.Items {
			if page.Items[i].ID.String() == posted["id"] {
				found = &page.Items[i]
			}
		}
		if found == nil || found.Bot == nil || found.Bot.Name != "Release bot" || found.Bot.Interactive {
			t.Fatalf("the stored message: %+v", found)
		}

		// A reply in the thread of the message.
		reply := f.ok(issued.Token, "post_message", map[string]any{"conversation_id": channel, "thread_root_id": posted["id"], "body": "Notes are in the wiki"})
		if reply["thread_root_id"] != posted["id"] {
			t.Errorf("reply: %v", reply)
		}
		thread := f.ok(issued.Token, "get_thread", map[string]any{"message_id": posted["id"]})
		encoded, _ := json.Marshal(thread)
		if !strings.Contains(string(encoded), "Notes are in the wiki") {
			t.Errorf("the thread lacks the reply: %s", encoded)
		}
		// A reply is no thread root.
		if got := f.call(issued.Token, "post_message", map[string]any{"conversation_id": channel, "thread_root_id": reply["id"], "body": "x"}); got.error != "Invalid thread_root_id" {
			t.Errorf("reply to a reply: %+v", got)
		}
	})
}

func TestAnAgentPostsOnlyWhereItsMemberMay(t *testing.T) {
	eachBackend(t, func(t *testing.T, f *fixture) {
		colleague := f.member("colleague@example.com")
		writer := f.chatToken("Agent", apitokens.ChatWrite).Token
		store := chat.NewStore(f.database)
		ctx := context.Background()

		// A private channel without the token's member does not exist for the agent.
		hidden := f.channel(colleague, "secret", chat.KindPrivate)
		if got := f.call(writer, "post_message", map[string]any{"conversation_id": hidden, "body": "hi"}); got.refusal != "Resource is not available" {
			t.Errorf("post into a hidden channel: %+v", got)
		}
		// Never a direct message.
		dm, err := store.OpenDm(ctx, f.workspaceID, f.ownerID, []id.ID{colleague})
		if err != nil {
			t.Fatal(err)
		}
		if got := f.call(writer, "post_message", map[string]any{"conversation_id": dm.Value.ID, "body": "hi"}); !strings.Contains(got.refusal, "channels only") {
			t.Errorf("post into a DM: %+v", got)
		}
		// Not into an archived channel.
		archived := f.channel(f.ownerID, "old-project", chat.KindPublic)
		if _, err := store.ArchiveChannel(ctx, f.workspaceID, f.ownerID, archived); err != nil {
			t.Fatal(err)
		}
		if got := f.call(writer, "post_message", map[string]any{"conversation_id": archived, "body": "hi"}); !strings.Contains(got.refusal, "archived") {
			t.Errorf("post into an archived channel: %+v", got)
		}
		// Bodies: not blank, and refused (not cut) over the limit.
		mine := f.channel(f.ownerID, "team", chat.KindPublic)
		if got := f.call(writer, "post_message", map[string]any{"conversation_id": mine, "body": "   "}); got.error != "Invalid body" {
			t.Errorf("blank body: %+v", got)
		}
		limit, err := store.MessageMaxChars(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := f.call(writer, "post_message", map[string]any{"conversation_id": mine, "body": strings.Repeat("a", limit+1)}); !strings.HasPrefix(got.error, "The message is longer than") {
			t.Errorf("body over the limit: %+v", got)
		}
		if got := f.call(writer, "post_message", map[string]any{"conversation_id": mine, "body": "hi", "username": "Owner"}); got.error != "Invalid tool arguments" {
			t.Errorf("an agent chose its own name: %+v", got)
		}
		page, err := store.ListMessages(ctx, f.workspaceID, f.ownerID, mine, chat.MessageCursor{})
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range page.Items {
			if message.Bot != nil {
				t.Errorf("a refused post was stored: %+v", message)
			}
		}
	})
}
