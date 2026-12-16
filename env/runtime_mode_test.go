package env

import "testing"

func TestRuntimeModes(t *testing.T) {
	for _, tc := range []struct {
		mode, claim             string
		http, background, valid bool
	}{
		{"", "false", true, false, true}, {"api", "false", true, false, true},
		{"worker", "true", false, true, true}, {"combined", "true", true, true, true},
		{"api", "true", false, false, false}, {"combined", "false", false, false, false},
		{"invalid", "false", false, false, false}, {"worker", "invalid", false, false, false},
	} {
		t.Run(tc.mode+tc.claim, func(t *testing.T) {
			t.Setenv("DEPLOYMENT_RUNTIME_MODE", tc.mode)
			t.Setenv("BACKGROUND_WORK_CLAIM_ENABLED", tc.claim)
			mode, err := LoadRuntimeMode()
			if (err == nil) != tc.valid {
				t.Fatalf("mode=%s err=%v", mode, err)
			}
			if err == nil && (mode.ServesHTTP() != tc.http || mode.RunsBackground() != tc.background) {
				t.Fatalf("unexpected lifecycle: %s", mode)
			}
		})
	}
}

func TestWorkerCompatibilityModeSelection(t *testing.T) {
	for _, tc := range []struct {
		mode, claims string
		valid        bool
	}{{"", "true", true}, {"worker", "true", true}, {"api", "false", false}, {"combined", "true", false}, {"", "false", false}} {
		t.Run(tc.mode+tc.claims, func(t *testing.T) {
			t.Setenv("DEPLOYMENT_RUNTIME_MODE", tc.mode)
			t.Setenv("BACKGROUND_WORK_CLAIM_ENABLED", tc.claims)
			if err := SelectWorkerRuntime(); (err == nil) != tc.valid {
				t.Fatalf("selection error=%v", err)
			}
		})
	}
}
