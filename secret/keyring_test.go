package secret

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"
)

type manifestLoaderStub struct{ manifest KeyringManifest }

func (s manifestLoaderStub) Load(context.Context) (KeyringManifest, error) { return s.manifest, nil }

type unwrapStub struct{ keys map[string][]byte }

func (s unwrapStub) Unwrap(_ context.Context, _ []byte, encryptionContext map[string]string) ([]byte, error) {
	key := s.keys[encryptionContext["key_id"]]
	if key == nil {
		return nil, errors.New("missing")
	}
	return append([]byte(nil), key...), nil
}

func TestMemoryKeyringBindsContextAndRotatesPreviousKey(t *testing.T) {
	const oldID = "019c047a-0f59-7065-9537-0a56d4055801"
	const newID = "019c047a-0f59-7065-9537-0a56d4055802"
	old := keyringForTest(t, oldID, KeyActive)
	envelope, err := old.Seal(context.Background(), SealRequest{TenantID: "tenant-1", Subject: "account-1", Purpose: "algotrade.broker_credentials", Secret: Secret{Values: map[string]string{"api_key": "secret"}}})
	if err != nil {
		t.Fatal(err)
	}
	manifest := testManifest(newID, KeyActive)
	manifest.Keys = append(manifest.Keys, WrappedKeyVersion{ID: oldID, State: KeyDecryptOnly, WrappedKey: base64.RawStdEncoding.EncodeToString([]byte("old")), CreatedAt: time.Now()})
	store, err := LoadMemoryKeyring(context.Background(), manifestLoaderStub{manifest}, unwrapStub{keys: map[string][]byte{oldID: []byte("11111111111111111111111111111111"), newID: []byte("22222222222222222222222222222222")}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.OpenBound(context.Background(), OpenRequest{TenantID: "wrong", Subject: "account-1", Purpose: "algotrade.broker_credentials", Envelope: envelope}); !errors.Is(err, ErrContextMismatch) {
		t.Fatalf("wrong context error=%v", err)
	}
	opened, err := store.OpenBound(context.Background(), OpenRequest{TenantID: "tenant-1", Subject: "account-1", Purpose: "algotrade.broker_credentials", Envelope: envelope})
	if err != nil || opened.Values["api_key"] != "secret" {
		t.Fatalf("opened=%v err=%v", opened, err)
	}
	rotated, err := store.Rotate(context.Background(), envelope)
	if err != nil {
		t.Fatal(err)
	}
	if id, err := EnvelopeKeyIDV2(rotated); err != nil || id != newID {
		t.Fatalf("key id=%q err=%v", id, err)
	}
	store.Destroy()
	if _, err := store.Open(context.Background(), rotated); !errors.Is(err, ErrDestroyed) {
		t.Fatalf("destroyed error=%v", err)
	}
}

func TestManifestRequiresExactlyOneActiveKey(t *testing.T) {
	manifest := testManifest("019c047a-0f59-7065-9537-0a56d4055801", KeyCandidate)
	if _, err := LoadMemoryKeyring(context.Background(), manifestLoaderStub{manifest}, unwrapStub{}); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("error=%v", err)
	}
}

func keyringForTest(t *testing.T, id string, state KeyState) *MemoryKeyring {
	t.Helper()
	store, err := LoadMemoryKeyring(context.Background(), manifestLoaderStub{testManifest(id, state)}, unwrapStub{keys: map[string][]byte{id: []byte("11111111111111111111111111111111")}})
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func testManifest(id string, state KeyState) KeyringManifest {
	return KeyringManifest{SchemaVersion: 1, Generation: 1, Environment: "test", Purpose: "algotrade.broker_credentials", KMSKeyARN: "arn:test", Keys: []WrappedKeyVersion{{ID: id, State: state, WrappedKey: base64.RawStdEncoding.EncodeToString([]byte("wrapped")), CreatedAt: time.Now()}}}
}
