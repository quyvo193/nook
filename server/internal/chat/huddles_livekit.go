package chat

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/coollabsio/orbit/server/internal/platform/config"
)

// liveKit talks to a LiveKit server (self-hosted or LiveKit Cloud): it mints join tokens, calls the RoomService
// API (Twirp, JSON) and checks webhook signatures. A token is a JWT signed with the API secret (HS256), its
// issuer is the API key.
type liveKit struct {
	url, apiURL, key string
	secret           []byte
	client           *http.Client
}

func newLiveKit(c *config.LiveKitConfig) *liveKit {
	return &liveKit{url: c.URL, apiURL: c.APIURL(), key: c.APIKey, secret: []byte(c.APISecret.Expose()),
		client: &http.Client{Timeout: 10 * time.Second}}
}

// videoGrant is the "video" claim of a LiveKit token.
type videoGrant struct {
	RoomJoin          bool     `json:"roomJoin,omitempty"`
	RoomList          bool     `json:"roomList,omitempty"`
	RoomAdmin         bool     `json:"roomAdmin,omitempty"`
	Room              string   `json:"room,omitempty"`
	CanPublish        *bool    `json:"canPublish,omitempty"`
	CanSubscribe      *bool    `json:"canSubscribe,omitempty"`
	CanPublishData    *bool    `json:"canPublishData,omitempty"`
	CanPublishSources []string `json:"canPublishSources,omitempty"`
}

type liveKitClaims struct {
	jwt.RegisteredClaims
	Name  string      `json:"name,omitempty"`
	Video *videoGrant `json:"video,omitempty"`
	// The webhook body's SHA-256 (base64), in the token of a webhook request.
	SHA256 string `json:"sha256,omitempty"`
}

func (l *liveKit) sign(identity, name string, video *videoGrant, ttl time.Duration) (string, error) {
	now := time.Now()
	claims := liveKitClaims{
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    l.key,
			Subject:   identity,
			NotBefore: jwt.NewNumericDate(now.Add(-10 * time.Second)),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
		Name:  name,
		Video: video,
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(l.secret)
}

// joinToken lets one person join one room with microphone, camera and screen share.
func (l *liveKit) joinToken(room, identity, name string) (string, error) {
	yes := true
	return l.sign(identity, name, &videoGrant{
		RoomJoin: true, Room: room, CanPublish: &yes, CanSubscribe: &yes, CanPublishData: &yes,
		CanPublishSources: []string{"microphone", "camera", "screen_share", "screen_share_audio"},
	}, 2*time.Hour)
}

// verifyWebhook checks the Authorization header of a webhook: a token of our API key whose sha256 claim is the
// body's hash.
func (l *liveKit) verifyWebhook(header string, body []byte) error {
	raw := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if raw == "" {
		return errors.New("no authorization")
	}
	var claims liveKitClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return l.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithLeeway(time.Minute))
	if err != nil {
		return err
	}
	if claims.Issuer != l.key {
		return errors.New("unknown api key")
	}
	sum := sha256.Sum256(body)
	want := base64.StdEncoding.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(claims.SHA256), []byte(want)) != 1 {
		return errors.New("body hash does not match")
	}
	return nil
}

// liveKitParticipant is the part of a ParticipantInfo that Nook reads. Protobuf JSON writes int64 as a string.
type liveKitParticipant struct {
	Identity string      `json:"identity"`
	JoinedAt flexibleInt `json:"joinedAt"`
}

type flexibleInt int64

func (f *flexibleInt) UnmarshalJSON(data []byte) error {
	text := strings.Trim(string(data), `"`)
	if text == "" || text == "null" {
		*f = 0
		return nil
	}
	n, err := strconv.ParseInt(text, 10, 64)
	*f = flexibleInt(n)
	return err
}

// errRoomNotFound: LiveKit has no such room (nobody is in it).
var errRoomNotFound = errors.New("livekit room not found")

func (l *liveKit) call(ctx context.Context, method string, video *videoGrant, request, response any) error {
	token, err := l.sign("nook", "", video, time.Minute)
	if err != nil {
		return err
	}
	body, err := json.Marshal(request)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, l.apiURL+"/twirp/livekit.RoomService/"+method,
		bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := l.client.Do(req)
	if err != nil {
		return fmt.Errorf("livekit %s: %w", method, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("livekit %s: %w", method, err)
	}
	if res.StatusCode != http.StatusOK {
		var twirp struct {
			Code string `json:"code"`
			Msg  string `json:"msg"`
		}
		_ = json.Unmarshal(data, &twirp)
		if twirp.Code == "not_found" || res.StatusCode == http.StatusNotFound {
			return errRoomNotFound
		}
		return fmt.Errorf("livekit %s: HTTP %d %s %s", method, res.StatusCode, twirp.Code, twirp.Msg)
	}
	return json.Unmarshal(data, response)
}

// listRooms is the names of the rooms that exist now.
func (l *liveKit) listRooms(ctx context.Context) ([]string, error) {
	var response struct {
		Rooms []struct {
			Name string `json:"name"`
		} `json:"rooms"`
	}
	if err := l.call(ctx, "ListRooms", &videoGrant{RoomList: true}, map[string]any{}, &response); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(response.Rooms))
	for _, room := range response.Rooms {
		names = append(names, room.Name)
	}
	return names, nil
}

// listParticipants is who is in a room now; none when the room does not exist.
func (l *liveKit) listParticipants(ctx context.Context, room string) ([]liveKitParticipant, error) {
	var response struct {
		Participants []liveKitParticipant `json:"participants"`
	}
	err := l.call(ctx, "ListParticipants", &videoGrant{RoomAdmin: true, Room: room},
		map[string]string{"room": room}, &response)
	if errors.Is(err, errRoomNotFound) {
		return nil, nil
	}
	return response.Participants, err
}
