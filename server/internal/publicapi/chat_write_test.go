package publicapi_test

// POST /chat/conversations/{conversation_id}/messages (chat:write) on SQLite and Postgres.

import (
	"context"
	"net/http"
	"testing"

	"github.com/coollabsio/orbit/server/internal/apitokens"
	"github.com/coollabsio/orbit/server/internal/chat"
	"github.com/coollabsio/orbit/server/internal/platform/db"
	"github.com/coollabsio/orbit/server/internal/testdb"
)

func TestATokenPostsAChatMessageAsABot(t *testing.T) {
	testdb.EachBackend(t, func(t *testing.T, database *db.Database) {
		f := setup(t, database)
		store := chat.NewStore(database)
		ctx := context.Background()
		channel, err := store.CreateChannel(ctx, f.workspace, f.owner, chat.ChannelCreate{Name: "deploys", Kind: chat.KindPrivate})
		if err != nil {
			t.Fatal(err)
		}
		path := f.base + "/chat/conversations/" + channel.Value.ID.String() + "/messages"
		writer := f.token(f.owner, nil, apitokens.ChatWrite)
		reader := f.token(f.owner, nil, apitokens.ChatRead)

		if got := reader.call(http.MethodPost, path, `{"body":"hi"}`); got.status != http.StatusForbidden || got.code() != "insufficient_scope" {
			t.Errorf("chat:read posts: %d %s", got.status, got.raw)
		}
		// A private channel without the token's member does not exist for the token.
		hidden, err := store.CreateChannel(ctx, f.workspace, f.member, chat.ChannelCreate{Name: "private-notes", Kind: chat.KindPrivate})
		if err != nil {
			t.Fatal(err)
		}
		hiddenPath := f.base + "/chat/conversations/" + hidden.Value.ID.String() + "/messages"
		if got := writer.call(http.MethodPost, hiddenPath, `{"body":"hi"}`); got.status != http.StatusNotFound || got.code() != "not_found" {
			t.Errorf("a token outside the channel posts: %d %s", got.status, got.raw)
		}
		if got := writer.call(http.MethodPost, path, `{"body":"hi","username":"Owner"}`); got.status != http.StatusBadRequest {
			t.Errorf("an unknown field: %d %s", got.status, got.raw)
		}
		if got := writer.call(http.MethodPost, path, `{"body":"  "}`); got.status != http.StatusBadRequest || got.code() != "invalid_request" {
			t.Errorf("a blank body: %d %s", got.status, got.raw)
		}

		posted := writer.call(http.MethodPost, path, `{"body":"Deploy **42** is live"}`)
		if posted.status != http.StatusCreated {
			t.Fatalf("post: %d %s", posted.status, posted.raw)
		}
		bot, _ := posted.body["bot"].(map[string]any)
		if bot == nil || bot["name"] != "test" || posted.body["body"] != "Deploy **42** is live" {
			t.Errorf("posted: %s", posted.raw)
		}
		rootID, _ := posted.body["id"].(string)
		reply := writer.call(http.MethodPost, path, `{"body":"Rolled back","thread_root_id":"`+rootID+`"}`)
		if reply.status != http.StatusCreated || reply.body["thread_root_id"] != rootID {
			t.Errorf("reply: %d %s", reply.status, reply.raw)
		}
		// chat:write includes chat:read.
		if got := writer.call(http.MethodGet, path, ""); got.status != http.StatusOK {
			t.Errorf("chat:write reads: %d %s", got.status, got.raw)
		}
	})
}
