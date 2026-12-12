package config

import (
	"net/url"
	"strings"
)

// Calls (huddles) through a LiveKit server, self-hosted or LiveKit Cloud. Nook only mints join tokens and reads
// LiveKit's webhooks; audio and video go between the browsers and LiveKit.
const (
	liveKitURLEnv           = "ORBIT_LIVEKIT_URL"
	liveKitAPIKeyEnv        = "ORBIT_LIVEKIT_API_KEY"
	liveKitAPISecretEnv     = "ORBIT_LIVEKIT_API_SECRET"
	liveKitAPISecretFileEnv = "ORBIT_LIVEKIT_API_SECRET_FILE"
)

// LiveKitConfig is the LiveKit project that Nook's calls use.
type LiveKitConfig struct {
	// The URL that clients connect to (wss://…). Nook calls its HTTP API at the same host (https://…).
	URL       string
	APIKey    string
	APISecret Secret
}

// APIURL is the base URL of LiveKit's HTTP API (Twirp): the client URL with http(s) in place of ws(s).
func (c LiveKitConfig) APIURL() string {
	u, _ := url.Parse(c.URL)
	switch u.Scheme {
	case "wss":
		u.Scheme = "https"
	case "ws":
		u.Scheme = "http"
	}
	return strings.TrimRight(u.String(), "/")
}

func isLiveKitKey(key string) bool {
	switch key {
	case liveKitURLEnv, liveKitAPIKeyEnv, liveKitAPISecretEnv, liveKitAPISecretFileEnv:
		return true
	}
	return false
}

// liveKitFromEnvironment reads ORBIT_LIVEKIT_*: all three set, or none (calls off). An empty value counts as unset,
// as Compose passes `${ORBIT_LIVEKIT_URL:-}` as an empty variable.
func liveKitFromEnvironment(env map[string]string) (*LiveKitConfig, error) {
	set := func(name string) bool { return strings.TrimSpace(env[name]) != "" }
	plain, file := set(liveKitAPISecretEnv), set(liveKitAPISecretFileEnv)
	if plain && file {
		return nil, &AmbiguousSecretError{Key: liveKitAPISecretEnv}
	}
	rawURL, hasURL := env[liveKitURLEnv], set(liveKitURLEnv)
	key, hasKey := env[liveKitAPIKeyEnv], set(liveKitAPIKeyEnv)
	secret := env[liveKitAPISecretEnv]
	if file {
		var err error
		if secret, err = readSecretFile(liveKitAPISecretFileEnv, env[liveKitAPISecretFileEnv]); err != nil {
			return nil, err
		}
	}
	hasSecret := plain || file
	if !hasURL && !hasKey && !hasSecret {
		return nil, nil
	}
	const together = "ORBIT_LIVEKIT_URL, ORBIT_LIVEKIT_API_KEY and ORBIT_LIVEKIT_API_SECRET are set together"
	for _, m := range []struct {
		key     string
		missing bool
	}{{liveKitURLEnv, !hasURL}, {liveKitAPIKeyEnv, !hasKey}, {liveKitAPISecretEnv, !hasSecret}} {
		if m.missing {
			return nil, invalid(m.key, together)
		}
	}
	rawURL = strings.TrimSpace(rawURL)
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "wss" && u.Scheme != "ws") || u.Host == "" || u.RawQuery != "" {
		return nil, invalid(liveKitURLEnv, "a ws:// or wss:// URL, for example wss://example.livekit.cloud")
	}
	key = strings.TrimSpace(key)
	secret = strings.TrimSpace(secret)
	if key == "" || secret == "" {
		return nil, invalid(liveKitAPIKeyEnv, together)
	}
	return &LiveKitConfig{URL: strings.TrimRight(rawURL, "/"), APIKey: key, APISecret: Secret(secret)}, nil
}
