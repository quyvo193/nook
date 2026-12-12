package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestLiveKitSettingsAreAllOrNothing(t *testing.T) {
	// applyEnvironment: the ORBIT_LIVEKIT_* keys are known, and read into Config.LiveKit.
	var none, full Config
	err := applyEnvironment(&none, map[string]string{})
	if err != nil || none.LiveKit != nil {
		t.Fatalf("no ORBIT_LIVEKIT_*: %+v, %v", none.LiveKit, err)
	}

	err = applyEnvironment(&full, map[string]string{
		"ORBIT_LIVEKIT_URL": " wss://nook.livekit.cloud/ ", "ORBIT_LIVEKIT_API_KEY": "APIabc",
		"ORBIT_LIVEKIT_API_SECRET": "s3cret",
	})
	if err != nil {
		t.Fatal(err)
	}
	lk := full.LiveKit
	if lk == nil || lk.URL != "wss://nook.livekit.cloud" || lk.APIKey != "APIabc" || lk.APISecret.Expose() != "s3cret" {
		t.Fatalf("parsed %+v", lk)
	}
	if lk.APIURL() != "https://nook.livekit.cloud" {
		t.Fatalf("API URL %q", lk.APIURL())
	}

	// Compose passes unset variables of the .env file as empty ones
	empty, err := liveKitFromEnvironment(map[string]string{"ORBIT_LIVEKIT_URL": "", "ORBIT_LIVEKIT_API_KEY": " ", "ORBIT_LIVEKIT_API_SECRET": ""})
	if err != nil || empty != nil {
		t.Fatalf("empty ORBIT_LIVEKIT_*: %+v, %v", empty, err)
	}
	if _, err := liveKitFromEnvironment(map[string]string{"ORBIT_LIVEKIT_URL": "wss://x.livekit.cloud", "ORBIT_LIVEKIT_API_KEY": ""}); err == nil {
		t.Fatal("a URL without key and secret was accepted")
	}
	if _, err := liveKitFromEnvironment(map[string]string{
		"ORBIT_LIVEKIT_URL": "https://x.livekit.cloud", "ORBIT_LIVEKIT_API_KEY": "k", "ORBIT_LIVEKIT_API_SECRET": "s",
	}); err == nil {
		t.Fatal("an https URL was accepted")
	}

	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fromFile, err := liveKitFromEnvironment(map[string]string{
		"ORBIT_LIVEKIT_URL": "ws://127.0.0.1:7880", "ORBIT_LIVEKIT_API_KEY": "devkey", "ORBIT_LIVEKIT_API_SECRET_FILE": file,
	})
	if err != nil || fromFile.APISecret.Expose() != "from-file" || fromFile.APIURL() != "http://127.0.0.1:7880" {
		t.Fatalf("secret file: %+v, %v", fromFile, err)
	}
	var ambiguous *AmbiguousSecretError
	if _, err := liveKitFromEnvironment(map[string]string{
		"ORBIT_LIVEKIT_URL": "ws://127.0.0.1:7880", "ORBIT_LIVEKIT_API_KEY": "devkey",
		"ORBIT_LIVEKIT_API_SECRET": "a", "ORBIT_LIVEKIT_API_SECRET_FILE": file,
	}); !errors.As(err, &ambiguous) {
		t.Fatalf("secret and secret file together: %v", err)
	}
}
