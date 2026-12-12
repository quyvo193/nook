package chat

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/coollabsio/orbit/server/internal/httpx"
	"github.com/coollabsio/orbit/server/internal/live"
	"github.com/coollabsio/orbit/server/internal/platform/config"
	"github.com/coollabsio/orbit/server/internal/platform/db"
	"github.com/coollabsio/orbit/server/internal/platform/id"
	"github.com/coollabsio/orbit/server/internal/platform/timestamp"
	"github.com/coollabsio/orbit/server/internal/session"
)

// Huddles are the calls of conversations, through LiveKit: each conversation has one room, `chat-<id>`. Nook
// mints the join tokens and keeps who is in each room (chat_huddle_participants), with LiveKit as the source of
// truth: a webhook, a client's sync request and a check every minute each read the room's participants from
// LiveKit's API and store them. A change goes to the conversation's audience on the live socket as a "huddle"
// signal with the whole list.

// HuddleParticipant is a person in a call.
type HuddleParticipant struct {
	UserID   id.ID `json:"user_id"`
	JoinedAt int64 `json:"joined_at"`
}

// HuddleRecord is the call of one conversation; no participants when nobody is in it.
type HuddleRecord struct {
	ConversationID id.ID               `json:"conversation_id"`
	Participants   []HuddleParticipant `json:"participants"`
}

// HuddleList is the calls going on in the conversations the caller can read.
type HuddleList struct {
	// Whether this server has calls (ORBIT_LIVEKIT_*).
	Enabled bool           `json:"enabled"`
	Huddles []HuddleRecord `json:"huddles"`
}

// HuddleJoin is what a client needs to join a conversation's call.
type HuddleJoin struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	Room  string `json:"room"`
}

const huddleRoomPrefix = "chat-"

func huddleRoom(conversationID id.ID) string { return huddleRoomPrefix + conversationID.String() }

func huddleConversation(room string) (id.ID, bool) {
	rest, ok := strings.CutPrefix(room, huddleRoomPrefix)
	if !ok {
		return id.ID{}, false
	}
	conversationID, err := id.Parse(rest)
	return conversationID, err == nil
}

// Huddles is the call service; Run checks the rooms every minute.
type Huddles struct {
	lk    *liveKit
	store *Store
	hub   *live.Hub
	mu    sync.Mutex
	locks map[id.ID]*sync.Mutex
}

// RegisterHuddles adds the call routes. With lk nil (no ORBIT_LIVEKIT_*), the list says calls are off and joining
// is refused.
func RegisterHuddles(r *httpx.Router, auth *session.Authenticator, store *Store, lk *config.LiveKitConfig) *Huddles {
	hs := &Huddles{store: store, hub: live.Of(store.db), locks: map[id.ID]*sync.Mutex{}}
	if lk != nil {
		hs.lk = newLiveKit(lk)
	}
	h := &routes{auth: auth, store: store, hub: hs.hub}
	const ws = "/api/v1/workspaces/{workspace_id}"
	r.Handle("GET "+ws+"/chat/huddles", func(c *httpx.Ctx) error { return hs.list(c, h) })
	r.Handle("POST "+ws+"/chat/conversations/{conversation_id}/huddle/join", func(c *httpx.Ctx) error { return hs.join(c, h) })
	r.Handle("POST "+ws+"/chat/conversations/{conversation_id}/huddle/sync", func(c *httpx.Ctx) error { return hs.syncRoute(c, h) })
	// LiveKit calls it, not a client: not in the API document.
	r.HandleUndocumented("POST /api/v1/livekit/webhook", hs.webhook)
	return hs
}

// errCallsOff answers a join on a server without LiveKit.
var errCallsOff = forbidden("Calls are not set up on this server.")

func (hs *Huddles) list(c *httpx.Ctx, h *routes) error {
	k, err := h.enter(c)
	if err != nil {
		return err
	}
	list, err := hs.store.ListHuddles(c.Context(), k.workspaceID, k.actorID)
	if err != nil {
		return problem(err)
	}
	list.Enabled = hs.lk != nil
	return c.OK(list)
}

func (hs *Huddles) join(c *httpx.Ctx, h *routes) error {
	k, err := h.enter(c)
	if err != nil {
		return err
	}
	conversationID, err := pathID(c, "conversation_id")
	if err != nil {
		return err
	}
	if hs.lk == nil {
		return problem(errCallsOff)
	}
	// The same rule as typing: a member of an open conversation.
	if _, err := hs.store.TypingRecipients(c.Context(), k.workspaceID, k.actorID, conversationID); err != nil {
		return problem(err)
	}
	name, err := hs.store.displayName(c.Context(), k.actorID)
	if err != nil {
		return problem(err)
	}
	room := huddleRoom(conversationID)
	token, err := hs.lk.joinToken(room, k.actorID.String(), name)
	if err != nil {
		return problem(err)
	}
	return c.OK(HuddleJoin{URL: hs.lk.url, Token: token, Room: room})
}

// syncRoute: a client joined or left a call; read the room from LiveKit now rather than wait for the webhook.
func (hs *Huddles) syncRoute(c *httpx.Ctx, h *routes) error {
	k, err := h.enter(c)
	if err != nil {
		return err
	}
	conversationID, err := pathID(c, "conversation_id")
	if err != nil {
		return err
	}
	if hs.lk == nil {
		return problem(errCallsOff)
	}
	if err := hs.store.canRead(c.Context(), k.workspaceID, k.actorID, conversationID); err != nil {
		return problem(err)
	}
	record, err := hs.sync(context.WithoutCancel(c.Context()), conversationID)
	if err != nil {
		return err
	}
	return c.OK(record)
}

// webhook is LiveKit's webhook (room and participant events). Its signature is checked; then the room is read
// again from LiveKit, so the order of the events does not matter.
func (hs *Huddles) webhook(c *httpx.Ctx) error {
	if hs.lk == nil {
		return problem(ErrNotFound)
	}
	body, err := io.ReadAll(io.LimitReader(c.R.Body, 1<<20))
	if err != nil {
		return problem(invalid("body"))
	}
	if err := hs.lk.verifyWebhook(c.R.Header.Get("Authorization"), body); err != nil {
		c.Log().Warn("livekit webhook refused", "error", err.Error())
		return httpx.NewError(401, "invalid_livekit_signature", "Invalid LiveKit signature",
			"The webhook signature is missing or not valid.")
	}
	var event struct {
		Event string `json:"event"`
		Room  struct {
			Name string `json:"name"`
		} `json:"room"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		return problem(invalid("body"))
	}
	switch event.Event {
	case "room_started", "room_finished", "participant_joined", "participant_left", "participant_connection_aborted":
		if conversationID, ok := huddleConversation(event.Room.Name); ok {
			if _, err := hs.sync(context.WithoutCancel(c.Context()), conversationID); err != nil {
				return err
			}
		}
	}
	return c.NoContent()
}

// Run checks every room once a minute, for missed webhooks (a server that was down, a dropped request).
func (hs *Huddles) Run(ctx context.Context) error {
	if hs.lk == nil {
		<-ctx.Done()
		return nil
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		if err := hs.reconcile(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("huddles: checking the calls failed; trying again in a minute", "error", err.Error())
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (hs *Huddles) reconcile(ctx context.Context) error {
	rooms, err := hs.lk.listRooms(ctx)
	if err != nil {
		return err
	}
	conversations := map[id.ID]bool{}
	for _, room := range rooms {
		if conversationID, ok := huddleConversation(room); ok {
			conversations[conversationID] = true
		}
	}
	stored, err := scanIDs(ctx, hs.store.db.Pool(), "SELECT DISTINCT conversation_id FROM chat_huddle_participants")
	if err != nil {
		return err
	}
	for _, conversationID := range stored {
		conversations[conversationID] = true
	}
	var firstErr error
	for conversationID := range conversations {
		if ctx.Err() != nil {
			return nil
		}
		if _, err := hs.sync(ctx, conversationID); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (hs *Huddles) lock(conversationID id.ID) func() {
	hs.mu.Lock()
	m := hs.locks[conversationID]
	if m == nil {
		m = &sync.Mutex{}
		hs.locks[conversationID] = m
	}
	hs.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// sync stores the participants that LiveKit has in the conversation's room, and tells the conversation's audience
// when they changed. One sync per conversation at a time, so an older read never replaces a newer one.
func (hs *Huddles) sync(ctx context.Context, conversationID id.ID) (HuddleRecord, error) {
	defer hs.lock(conversationID)()
	record := HuddleRecord{ConversationID: conversationID, Participants: []HuddleParticipant{}}
	participants, err := hs.lk.listParticipants(ctx, huddleRoom(conversationID))
	if err != nil {
		return record, err
	}
	now := int64(timestamp.Now())
	present := map[id.ID]int64{}
	for _, p := range participants {
		userID, err := id.Parse(p.Identity)
		if err != nil {
			continue
		}
		joined := int64(p.JoinedAt) * 1000
		if joined <= 0 || joined > now {
			joined = now
		}
		present[userID] = joined
	}
	result, err := hs.store.replaceHuddle(ctx, conversationID, present)
	if err != nil || result == nil {
		return record, err
	}
	record.Participants = result.participants
	if result.changed {
		hs.hub.Signal(result.workspaceID, result.recipients, LiveTopic, map[string]any{
			"type":            "huddle",
			"conversation_id": conversationID,
			"participants":    record.Participants,
		})
	}
	return record, nil
}

type replacedHuddle struct {
	workspaceID  id.ID
	recipients   live.Recipients
	participants []HuddleParticipant
	changed      bool
}

// replaceHuddle sets who is in a conversation's call. Nil when the conversation does not exist (any more).
func (s *Store) replaceHuddle(ctx context.Context, conversationID id.ID, present map[id.ID]int64) (*replacedHuddle, error) {
	var workspaceID id.ID
	var kind string
	err := s.db.Pool().QueryRowContext(ctx, "SELECT workspace_id, kind FROM chat_conversations WHERE id = $1",
		conversationID).Scan(&workspaceID, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tx, err := s.db.WorkspaceTransaction(ctx, workspaceID.String())
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	stored := map[id.ID]int64{}
	rows, err := tx.QueryContext(ctx,
		"SELECT user_id, joined_at FROM chat_huddle_participants WHERE conversation_id = $1", conversationID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var userID id.ID
		var joined int64
		if err := rows.Scan(&userID, &joined); err != nil {
			rows.Close()
			return nil, err
		}
		stored[userID] = joined
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	changed := false
	for userID := range stored {
		if _, ok := present[userID]; !ok {
			changed = true
			if _, err := tx.ExecContext(ctx,
				"DELETE FROM chat_huddle_participants WHERE conversation_id = $1 AND user_id = $2",
				conversationID, userID); err != nil {
				return nil, err
			}
		}
	}
	result := &replacedHuddle{workspaceID: workspaceID, participants: []HuddleParticipant{}}
	for userID, joined := range present {
		if old, ok := stored[userID]; ok {
			joined = old
		} else {
			changed = true
			if _, err := tx.ExecContext(ctx, "INSERT INTO chat_huddle_participants "+
				"(conversation_id, user_id, workspace_id, joined_at) VALUES ($1, $2, $3, $4) "+
				"ON CONFLICT (conversation_id, user_id) DO NOTHING",
				conversationID, userID, workspaceID, joined); err != nil {
				return nil, err
			}
		}
		result.participants = append(result.participants, HuddleParticipant{UserID: userID, JoinedAt: joined})
	}
	sortParticipants(result.participants)
	if !changed {
		return result, nil
	}
	if kind == string(KindPublic) {
		result.recipients = live.Workspace()
	} else {
		members, err := memberIDs(ctx, tx, conversationID)
		if err != nil {
			return nil, err
		}
		result.recipients = live.Users(members...)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	result.changed = true
	return result, nil
}

func sortParticipants(list []HuddleParticipant) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].JoinedAt != list[j].JoinedAt {
			return list[i].JoinedAt < list[j].JoinedAt
		}
		return list[i].UserID.String() < list[j].UserID.String()
	})
}

// ListHuddles is the calls with someone in them, in the conversations of the workspace that the caller can read.
func (s *Store) ListHuddles(ctx context.Context, workspaceID, actorID id.ID) (HuddleList, error) {
	list := HuddleList{Huddles: []HuddleRecord{}}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return list, err
	}
	defer conn.Close()
	rows, err := conn.QueryContext(ctx, "SELECT conversation_id, user_id, joined_at FROM chat_huddle_participants "+
		"WHERE workspace_id = $1 ORDER BY conversation_id, joined_at, user_id", workspaceID)
	if err != nil {
		return list, err
	}
	byConversation := map[id.ID]*HuddleRecord{}
	var order []id.ID
	for rows.Next() {
		var conversationID, userID id.ID
		var joined int64
		if err := rows.Scan(&conversationID, &userID, &joined); err != nil {
			rows.Close()
			return list, err
		}
		record := byConversation[conversationID]
		if record == nil {
			record = &HuddleRecord{ConversationID: conversationID}
			byConversation[conversationID] = record
			order = append(order, conversationID)
		}
		record.Participants = append(record.Participants, HuddleParticipant{UserID: userID, JoinedAt: joined})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return list, err
	}
	for _, conversationID := range order {
		if _, err := loadAccess(ctx, conn, workspaceID, actorID, conversationID); err != nil {
			if errors.Is(err, ErrNotFound) {
				continue
			}
			return list, err
		}
		record := byConversation[conversationID]
		sortParticipants(record.Participants)
		list.Huddles = append(list.Huddles, *record)
	}
	return list, nil
}

// canRead: the caller can read the conversation.
func (s *Store) canRead(ctx context.Context, workspaceID, actorID, conversationID id.ID) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	_, err = loadAccess(ctx, conn, workspaceID, actorID, conversationID)
	return err
}

func (s *Store) displayName(ctx context.Context, userID id.ID) (string, error) {
	var name string
	err := s.db.Pool().QueryRowContext(ctx, "SELECT display_name FROM users WHERE id = $1", userID).Scan(&name)
	return name, err
}

var _ db.Querier = (*sql.Conn)(nil)
