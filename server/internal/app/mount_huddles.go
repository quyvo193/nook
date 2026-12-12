package app

import (
	"github.com/coollabsio/orbit/server/internal/chat"
	"github.com/coollabsio/orbit/server/internal/httpx"
)

// Calls (huddles) of chat conversations through LiveKit (ORBIT_LIVEKIT_*); a Nook addition, apart from upstream's
// chat mount so that merges stay simple.
func init() {
	register(func(m *Mount) error {
		if lk := m.Config.LiveKit; lk != nil {
			httpx.AllowCalls(lk.URL)
		}
		huddles := chat.RegisterHuddles(m.Router, m.Auth, chat.NewStore(m.DB), m.Config.LiveKit)
		m.Service("huddles check", huddles.Run)
		return nil
	})
}
