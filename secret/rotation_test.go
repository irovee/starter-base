package secret

import (
	"context"
	"sort"
	"testing"
)

type rotationTargetStub struct {
	records  map[string]RotationRecord
	conflict map[string]bool
}

func (s *rotationTargetStub) ListByKeyID(_ context.Context, keyID, cursor string, limit int) ([]RotationRecord, error) {
	ids := make([]string, 0)
	for id, record := range s.records {
		if record.KeyID == keyID && id > cursor {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) > limit {
		ids = ids[:limit]
	}
	out := make([]RotationRecord, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.records[id])
	}
	return out, nil
}
func (s *rotationTargetStub) CompareAndSwapEnvelope(_ context.Context, record RotationRecord, envelope Envelope, keyID string) (bool, error) {
	if s.conflict[record.ID] {
		delete(s.conflict, record.ID)
		return false, nil
	}
	current := s.records[record.ID]
	if current.Envelope != record.Envelope || current.KeyID != record.KeyID {
		return false, nil
	}
	current.Envelope = envelope
	current.KeyID = keyID
	s.records[record.ID] = current
	return true, nil
}
func (s *rotationTargetStub) CountByKeyID(_ context.Context, keyID string) (int64, error) {
	var count int64
	for _, record := range s.records {
		if record.KeyID == keyID {
			count++
		}
	}
	return count, nil
}

func TestRotationRunnerRepeatsSweepAfterConcurrentConflict(t *testing.T) {
	const oldID = "019c047a-0f59-7065-9537-0a56d4055801"
	const newID = "019c047a-0f59-7065-9537-0a56d4055802"
	old := keyringForTest(t, oldID, KeyActive)
	manifest := testManifest(newID, KeyActive)
	manifest.Keys = append(manifest.Keys, WrappedKeyVersion{ID: oldID, State: KeyDecryptOnly, WrappedKey: testManifest(oldID, KeyActive).Keys[0].WrappedKey})
	store, err := LoadMemoryKeyring(context.Background(), manifestLoaderStub{manifest}, unwrapStub{keys: map[string][]byte{oldID: []byte("11111111111111111111111111111111"), newID: []byte("22222222222222222222222222222222")}})
	if err != nil {
		t.Fatal(err)
	}
	target := &rotationTargetStub{records: map[string]RotationRecord{}, conflict: map[string]bool{"019c047a-0f59-7065-9537-0a56d4055811": true}}
	for i, id := range []string{"019c047a-0f59-7065-9537-0a56d4055810", "019c047a-0f59-7065-9537-0a56d4055811"} {
		env, sealErr := old.Seal(context.Background(), SealRequest{TenantID: "tenant", Subject: id, Purpose: "algotrade.broker_credentials", Secret: Secret{Values: map[string]string{"value": string(rune('a' + i))}}})
		if sealErr != nil {
			t.Fatal(sealErr)
		}
		target.records[id] = RotationRecord{ID: id, TenantID: "tenant", Subject: id, Purpose: "algotrade.broker_credentials", Envelope: env, KeyID: oldID}
	}
	progress, err := (RotationRunner{Store: store, Target: target, BatchSize: 1}).RunUntilComplete(context.Background(), oldID, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !progress.Complete || progress.Rotated != 2 || progress.Conflicts != 1 || progress.Remaining != 0 {
		t.Fatalf("progress=%#v", progress)
	}
}
