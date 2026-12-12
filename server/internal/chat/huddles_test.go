package chat_test

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/coollabsio/orbit/server/internal/chat"
	"github.com/coollabsio/orbit/server/internal/httpx"
	"github.com/coollabsio/orbit/server/internal/platform/config"
	"github.com/coollabsio/orbit/server/internal/platform/db"
	"github.com/coollabsio/orbit/server/internal/platform/files"
	"github.com/coollabsio/orbit/server/internal/session"
	"github.com/coollabsio/orbit/server/internal/testdb"
)

const (
	fakeLiveKitKey    = "APItest"
	fakeLiveKitSecret = "test-secret-that-is-long-enough-for-hs256"
)

// fakeLiveKit is LiveKit's RoomService API (ListRooms, ListParticipants) over a set of rooms. It checks that every
// call has a token of the test key with the grant the method needs.
type fakeLiveKit struct {
	t      *testing.T
	mu     sync.Mutex
	rooms  map[string][]string // room → identities
	server *httptest.Server
}

func newFakeLiveKit(t *testing.T) *fakeLiveKit {
	f := &fakeLiveKit{t: t, rooms: map[string][]string{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeLiveKit) config() *config.LiveKitConfig {
	return &config.LiveKitConfig{URL: "ws" + strings.TrimPrefix(f.server.URL, "http"), APIKey: fakeLiveKitKey,
		APISecret: config.Secret(fakeLiveKitSecret)}
}

func (f *fakeLiveKit) set(room string, identities ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(identities) == 0 {
		delete(f.rooms, room)
		return
	}
	f.rooms[room] = identities
}

func (f *fakeLiveKit) serve(w http.ResponseWriter, r *http.Request) {
	claims := parseLiveKitToken(f.t, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	video, _ := claims["video"].(map[string]any)
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/twirp/livekit.RoomService/ListRooms":
		if video["roomList"] != true {
			http.Error(w, `{"code":"permission_denied"}`, http.StatusUnauthorized)
			return
		}
		rooms := []map[string]any{}
		for name := range f.rooms {
			rooms = append(rooms, map[string]any{"name": name})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"rooms": rooms})
	case "/twirp/livekit.RoomService/ListParticipants":
		room, _ := body["room"].(string)
		if video["roomAdmin"] != true || video["room"] != room {
			http.Error(w, `{"code":"permission_denied"}`, http.StatusUnauthorized)
			return
		}
		identities, ok := f.rooms[room]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"not_found","msg":"requested room does not exist"}`))
			return
		}
		participants := []map[string]any{}
		for _, identity := range identities {
			// Protobuf JSON: int64 as a string.
			participants = append(participants, map[string]any{"identity": identity, "joinedAt": "1700000000"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"participants": participants})
	default:
		http.NotFound(w, r)
	}
}

func parseLiveKitToken(t *testing.T, raw string) jwt.MapClaims {
	t.Helper()
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) { return []byte(fakeLiveKitSecret), nil },
		jwt.WithValidMethods([]string{"HS256"})); err != nil {
		t.Fatalf("LiveKit token %q: %v", raw, err)
	}
	if claims["iss"] != fakeLiveKitKey {
		t.Fatalf("LiveKit token issuer %v", claims["iss"])
	}
	return claims
}

// newHuddleWorld is newWorld with the call routes too; lk nil turns calls off.
func newHuddleWorld(t *testing.T, database *db.Database, lk *config.LiveKitConfig) (*world, user, *chat.Huddles) {
	t.Helper()
	router := httpx.NewRouter()
	uploads := files.NewUploadService(database, files.NewLocalBlobStore(t.TempDir()),
		files.NewAttachmentMutationCoordinator(), files.DefaultUploadLimits())
	auth := session.NewAuthenticator(database, session.SecureCookies())
	store := chat.NewStore(database).WithUploads(uploads)
	chat.Register(router, auth, store, chat.Services{PublicOrigin: "https://orbit.test", AppKey: &testAppKey, Development: true})
	huddles := chat.RegisterHuddles(router, auth, store, lk)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	ownerID := testdb.User(t, database, "owner@example.com")
	w := &world{t: t, database: database, server: server, workspace: testdb.Workspace(t, database, ownerID, "Acme")}
	return w, user{w, ownerID, testdb.Session(t, database, ownerID)}, huddles
}

func huddleOf(list map[string]any, conversation string) []string {
	for _, h := range list["huddles"].([]any) {
		record := h.(map[string]any)
		if record["conversation_id"] == conversation {
			var users []string
			for _, p := range record["participants"].([]any) {
				users = append(users, p.(map[string]any)["user_id"].(string))
			}
			return users
		}
	}
	return nil
}

// signedWebhook posts a LiveKit webhook, signed as LiveKit signs it (sha256 of the body in a token of the key).
func signedWebhook(t *testing.T, w *world, secret string, body string) int {
	t.Helper()
	sum := sha256.Sum256([]byte(body))
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": fakeLiveKitKey, "sha256": base64.StdEncoding.EncodeToString(sum[:]),
		"exp": time.Now().Add(time.Minute).Unix(), "nbf": time.Now().Add(-time.Minute).Unix(),
	}).SignedString([]byte(secret))
	if err != nil {
		t.Fatal(err)
	}
	request, _ := http.NewRequest("POST", w.server.URL+"/api/v1/livekit/webhook", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/webhook+json")
	request.Header.Set("Authorization", token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	return response.StatusCode
}

// nextHuddleFrame is the next "huddle" frame of the socket (presence frames come in between).
func nextHuddleFrame(t *testing.T, s *lvSock) map[string]any {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		frame, _ := s.next(time.Until(deadline))
		if frame != nil && lvEvent(frame)["type"] == "huddle" {
			return frame
		}
	}
	t.Fatal("no huddle frame")
	return nil
}

func huddleFrames(frames []map[string]any) []map[string]any {
	var out []map[string]any
	for _, f := range frames {
		if lvEvent(f)["type"] == "huddle" {
			out = append(out, f)
		}
	}
	return out
}

func TestHuddlesAreOffWithoutLiveKit(t *testing.T) {
	eachBackend(t, func(t *testing.T, database *db.Database) {
		w, owner, _ := newHuddleWorld(t, database, nil)
		list := owner.must(http.StatusOK, "GET", "/chat/huddles", nil)
		if list["enabled"] != false || len(list["huddles"].([]any)) != 0 {
			t.Fatalf("list without LiveKit: %v", list)
		}
		general := owner.channel("calls", "public")
		owner.must(http.StatusForbidden, "POST", "/chat/conversations/"+general+"/huddle/join", nil)
		if status := signedWebhook(t, w, fakeLiveKitSecret, `{"event":"room_started"}`); status != http.StatusNotFound {
			t.Fatalf("webhook without LiveKit: %d", status)
		}
	})
}

func TestHuddleJoinSyncWebhookAndCheck(t *testing.T) {
	eachBackend(t, func(t *testing.T, database *db.Database) {
		lk := newFakeLiveKit(t)
		w, owner, huddles := newHuddleWorld(t, database, lk.config())
		ada := w.join("ada", "member")
		bob := w.join("bob", "member")
		secret := owner.channel("secret", "private", ada)
		public := owner.channel("town", "public")

		// A member of the conversation gets a token for its room, with its user id and name.
		joined := ada.must(http.StatusOK, "POST", "/chat/conversations/"+secret+"/huddle/join", nil)
		room := "chat-" + secret
		if joined["room"] != room || joined["url"] != lk.config().URL {
			t.Fatalf("join answer %v", joined)
		}
		claims := parseLiveKitToken(t, joined["token"].(string))
		video := claims["video"].(map[string]any)
		if claims["sub"] != ada.id.String() || video["room"] != room || video["roomJoin"] != true ||
			video["canPublish"] != true || video["roomAdmin"] != nil {
			t.Fatalf("join token claims %v", claims)
		}
		// Others cannot: the private channel does not exist for Bob, and a public channel does not for a guest.
		// Every member is in a public channel.
		bob.must(http.StatusNotFound, "POST", "/chat/conversations/"+secret+"/huddle/join", nil)
		bob.must(http.StatusOK, "POST", "/chat/conversations/"+public+"/huddle/join", nil)
		guest := w.join("gus", "guest")
		guest.must(http.StatusNotFound, "POST", "/chat/conversations/"+public+"/huddle/join", nil)

		ownerSocket, _ := lvClient(owner)
		bobSocket, _ := lvClient(bob)

		// Ada and the owner are in the room: a sync stores them and tells the channel's members.
		lk.set(room, ada.id.String(), owner.id.String(), "not-a-user")
		synced := ada.must(http.StatusOK, "POST", "/chat/conversations/"+secret+"/huddle/sync", nil)
		if got := len(synced["participants"].([]any)); got != 2 {
			t.Fatalf("sync answer %v", synced)
		}
		frame := nextHuddleFrame(t, ownerSocket)
		event := lvEvent(frame)
		if event["type"] != "huddle" || event["conversation_id"] != secret || len(event["participants"].([]any)) != 2 {
			t.Fatalf("huddle frame %v", frame)
		}
		if _, numbered := frame["seq"]; numbered {
			t.Fatalf("huddle signal is numbered: %v", frame)
		}
		if frames := huddleFrames(bobSocket.drain()); len(frames) != 0 {
			t.Fatalf("Bob heard of the private call: %v", frames)
		}
		if got := huddleOf(owner.must(http.StatusOK, "GET", "/chat/huddles", nil), secret); len(got) != 2 {
			t.Fatalf("owner's list: %v", got)
		}
		if got := huddleOf(bob.must(http.StatusOK, "GET", "/chat/huddles", nil), secret); got != nil {
			t.Fatalf("Bob sees the private call: %v", got)
		}
		// The same participants again change nothing and send nothing.
		ada.must(http.StatusOK, "POST", "/chat/conversations/"+secret+"/huddle/sync", nil)
		if frames := huddleFrames(ownerSocket.drain()); len(frames) != 0 {
			t.Fatalf("a sync without change sent %v", frames)
		}

		// A webhook with a wrong signature is refused; a signed one reads the room again.
		lk.set(room, owner.id.String())
		body := `{"event":"participant_left","room":{"name":"` + room + `"},"participant":{"identity":"` + ada.id.String() + `"}}`
		if status := signedWebhook(t, w, "wrong-secret-wrong-secret-wrong-secret", body); status != http.StatusUnauthorized {
			t.Fatalf("webhook with a wrong signature: %d", status)
		}
		if status := signedWebhook(t, w, fakeLiveKitSecret, body); status != http.StatusNoContent {
			t.Fatalf("signed webhook: %d", status)
		}
		if got := huddleOf(owner.must(http.StatusOK, "GET", "/chat/huddles", nil), secret); len(got) != 1 || got[0] != owner.id.String() {
			t.Fatalf("after Ada left: %v", got)
		}

		// A missed webhook: the room is gone, and the check finds it.
		lk.set(room)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- huddles.Run(ctx) }()
		deadline := time.Now().Add(5 * time.Second)
		for huddleOf(owner.must(http.StatusOK, "GET", "/chat/huddles", nil), secret) != nil {
			if time.Now().After(deadline) {
				t.Fatal("the check did not clear the ended call")
			}
			time.Sleep(50 * time.Millisecond)
		}
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}
