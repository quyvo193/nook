package httpx

import (
	"net/url"
	"strings"
	"sync/atomic"
)

// Calls (Nook's huddles, through LiveKit) need two things the default policy refuses: the page connects to the
// LiveKit server (connect-src), and it uses the camera and the microphone (Permissions-Policy). Both stay closed
// until AllowCalls names the LiveKit server, which the call mount does when ORBIT_LIVEKIT_URL is set.
var callSources atomic.Pointer[string]

// AllowCalls opens the policy for the LiveKit server at liveKitURL (ws:// or wss://): its WebSocket and HTTP
// origins, and every LiveKit Cloud host for a *.livekit.cloud project (the client picks a region's host).
func AllowCalls(liveKitURL string) {
	u, err := url.Parse(liveKitURL)
	if err != nil || u.Host == "" {
		return
	}
	httpScheme := "https"
	if u.Scheme == "ws" {
		httpScheme = "http"
	}
	sources := u.Scheme + "://" + u.Host + " " + httpScheme + "://" + u.Host
	if strings.HasSuffix(u.Hostname(), ".livekit.cloud") {
		sources += " wss://*.livekit.cloud https://*.livekit.cloud"
	}
	callSources.Store(&sources)
}

// callPolicy is the connect-src directive ("" for the default, default-src 'self') and the camera and microphone
// allowance of the Permissions-Policy.
func callPolicy() (connectSource, devices string) {
	sources := callSources.Load()
	if sources == nil {
		return "", "camera=(), microphone=()"
	}
	return "connect-src 'self' " + *sources + "; ", "camera=(self), microphone=(self), display-capture=(self)"
}
