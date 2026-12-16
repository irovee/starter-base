package objectstore

import (
	"strings"
	"testing"
	"time"
)

func TestValidateTenantKey(t *testing.T) {
	for _, key := range []string{"01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/file", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/ai/run/artifact/v1.mp4"} {
		if err := ValidateTenantKey("01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", key); err != nil {
			t.Fatalf("valid key %q: %v", key, err)
		}
	}
	for _, key := range []string{"01890f8e-7b6d-7cc0-88c4-dc0c0c07398b/file", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/../01890f8e-7b6d-7cc0-88c4-dc0c0c07398b/file", "/01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/file", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a//file", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a\\file", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a%2ffile", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/%5Cfile"} {
		if err := ValidateTenantKey("01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", key); err == nil {
			t.Fatalf("expected key %q to be rejected", key)
		}
	}
}

func TestAIKeyIsTenantScoped(t *testing.T) {
	key := AIKey("01890f8e-7b6d-7cc0-88c4-dc0c0c07398a", "run-1", "artifact-1", 2, "mp4")
	if key != "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/ai/run-1/artifact-1/v2.mp4" {
		t.Fatalf("AIKey() = %q", key)
	}
	if !strings.HasPrefix(key, "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a/") {
		t.Fatalf("key is not tenant scoped: %q", key)
	}
}

func TestValidatePresignTTL(t *testing.T) {
	if err := ValidatePresignTTL(10 * time.Minute); err != nil {
		t.Fatalf("valid TTL: %v", err)
	}
	for _, ttl := range []time.Duration{0, -time.Second, 24*time.Hour + time.Nanosecond} {
		if err := ValidatePresignTTL(ttl); err == nil {
			t.Fatalf("expected TTL %s to be rejected", ttl)
		}
	}
}
