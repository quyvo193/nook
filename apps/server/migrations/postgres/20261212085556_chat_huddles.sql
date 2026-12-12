-- Postgres: the same change as apps/server/migrations/20261212085556_chat_huddles.sql
-- Who is in the call (huddle) of a conversation now, as LiveKit reported it (webhooks, then a check every minute).
-- A row per person: LiveKit gives one identity one connection, so a second device replaces the first.
CREATE TABLE chat_huddle_participants (
    conversation_id TEXT NOT NULL REFERENCES chat_conversations(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    workspace_id TEXT NOT NULL,
    joined_at BIGINT NOT NULL,
    PRIMARY KEY (conversation_id, user_id)
);
CREATE INDEX chat_huddle_participants_workspace ON chat_huddle_participants (workspace_id);
