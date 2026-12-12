package httpx

import (
	"net/http"
	"strings"
	"testing"
)

func TestCallsOpenConnectSourceAndDevicesOnlyWhenSetUp(t *testing.T) {
	t.Cleanup(func() { callSources.Store(nil) })
	closed := http.Header{}
	addSecurityHeaders(closed, true, cspSources{}, nil)
	if strings.Contains(closed.Get("Content-Security-Policy"), "connect-src") ||
		!strings.HasPrefix(closed.Get("Permissions-Policy"), "camera=(), microphone=()") {
		t.Fatalf("without calls: %q / %q", closed.Get("Content-Security-Policy"), closed.Get("Permissions-Policy"))
	}

	AllowCalls("wss://nook-abc.livekit.cloud")
	open := http.Header{}
	addSecurityHeaders(open, true, cspSources{}, nil)
	csp := open.Get("Content-Security-Policy")
	want := "connect-src 'self' wss://nook-abc.livekit.cloud https://nook-abc.livekit.cloud wss://*.livekit.cloud https://*.livekit.cloud; "
	if !strings.Contains(csp, want) || !strings.HasPrefix(csp, "default-src 'self'; ") {
		t.Fatalf("with LiveKit Cloud: %q", csp)
	}
	if got := open.Get("Permissions-Policy"); got != "camera=(self), microphone=(self), display-capture=(self), geolocation=(), payment=()" {
		t.Fatalf("permissions with calls: %q", got)
	}

	AllowCalls("ws://127.0.0.1:7880")
	local := http.Header{}
	addSecurityHeaders(local, false, cspSources{}, nil)
	if csp := local.Get("Content-Security-Policy"); !strings.Contains(csp, "connect-src 'self' ws://127.0.0.1:7880 http://127.0.0.1:7880; ") {
		t.Fatalf("self-hosted: %q", csp)
	}
}
