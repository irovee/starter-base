package secret

import (
	"errors"
	"testing"
	"time"
)

func TestKeyLifecycleRequiresPreloadAndSevenDayVerifiedRetirement(t *testing.T) {
	now := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	const oldID = "019c047a-0f59-7065-9537-0a56d4055801"
	const newID = "019c047a-0f59-7065-9537-0a56d4055802"
	manifest := testManifest(oldID, KeyActive)
	prepared, err := PrepareCandidate(manifest, GeneratedWrappedKey{ID: newID, WrappedKey: []byte("wrapped-v2"), CreatedAt: now})
	if err != nil || prepared.Generation != 2 {
		t.Fatalf("prepared=%#v err=%v", prepared, err)
	}
	promoted, err := PromoteCandidate(prepared, newID, now.Add(time.Hour))
	if err != nil || promoted.Generation != 3 {
		t.Fatalf("promoted=%#v err=%v", promoted, err)
	}
	if _, err := RetireDecryptOnly(promoted, oldID, RetirementApproval{Verified: true, RemainingRecords: 0, ReadyGeneration: 3, Now: now.Add(6 * 24 * time.Hour)}); !errors.Is(err, ErrRotationConflict) {
		t.Fatalf("early retirement error=%v", err)
	}
	if _, err := RetireDecryptOnly(promoted, oldID, RetirementApproval{Verified: true, RemainingRecords: 1, ReadyGeneration: 3, Now: now.Add(8 * 24 * time.Hour)}); !errors.Is(err, ErrRotationConflict) {
		t.Fatalf("remaining retirement error=%v", err)
	}
	retired, err := RetireDecryptOnly(promoted, oldID, RetirementApproval{Verified: true, RemainingRecords: 0, ReadyGeneration: 3, Now: now.Add(8 * 24 * time.Hour)})
	if err != nil || retired.Generation != 4 || len(retired.Keys) != 1 || retired.Keys[0].ID != newID {
		t.Fatalf("retired=%#v err=%v", retired, err)
	}
}
