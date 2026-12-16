package secret

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

const MinimumRetirementHold = 7 * 24 * time.Hour

type GeneratedWrappedKey struct {
	ID         string
	WrappedKey []byte
	CreatedAt  time.Time
}

type RetirementApproval struct {
	Verified         bool
	RemainingRecords int64
	ReadyGeneration  int64
	Now              time.Time
}

func PrepareCandidate(manifest KeyringManifest, generated GeneratedWrappedKey) (KeyringManifest, error) {
	if err := validateManifest(manifest); err != nil || strings.TrimSpace(generated.ID) == "" || len(generated.WrappedKey) == 0 {
		return KeyringManifest{}, ErrInvalidKey
	}
	for _, key := range manifest.Keys {
		if key.ID == generated.ID || key.State == KeyCandidate {
			return KeyringManifest{}, ErrRotationConflict
		}
	}
	manifest.Generation++
	manifest.Keys = append(manifest.Keys, WrappedKeyVersion{ID: generated.ID, State: KeyCandidate, WrappedKey: base64.RawStdEncoding.EncodeToString(generated.WrappedKey), CreatedAt: generated.CreatedAt.UTC()})
	return manifest, validateManifest(manifest)
}

func PromoteCandidate(manifest KeyringManifest, candidateID string, now time.Time) (KeyringManifest, error) {
	if err := validateManifest(manifest); err != nil {
		return KeyringManifest{}, err
	}
	found := false
	for index := range manifest.Keys {
		switch manifest.Keys[index].State {
		case KeyActive:
			manifest.Keys[index].State = KeyDecryptOnly
			manifest.Keys[index].RetireAfter = now.UTC().Add(MinimumRetirementHold)
		case KeyCandidate:
			if manifest.Keys[index].ID == candidateID {
				manifest.Keys[index].State = KeyActive
				manifest.Keys[index].PromotedAt = now.UTC()
				found = true
			}
		}
	}
	if !found {
		return KeyringManifest{}, ErrRotationConflict
	}
	manifest.Generation++
	return manifest, validateManifest(manifest)
}

func RetireDecryptOnly(manifest KeyringManifest, keyID string, approval RetirementApproval) (KeyringManifest, error) {
	if err := validateManifest(manifest); err != nil || !approval.Verified || approval.RemainingRecords != 0 || approval.ReadyGeneration != manifest.Generation {
		return KeyringManifest{}, ErrRotationConflict
	}
	now := approval.Now.UTC()
	removed := false
	keys := make([]WrappedKeyVersion, 0, len(manifest.Keys))
	for _, key := range manifest.Keys {
		if key.ID == keyID {
			if key.State != KeyDecryptOnly || key.RetireAfter.IsZero() || now.Before(key.RetireAfter) {
				return KeyringManifest{}, ErrRotationConflict
			}
			removed = true
			continue
		}
		keys = append(keys, key)
	}
	if !removed {
		return KeyringManifest{}, errors.Join(ErrRotationConflict, ErrInvalidKey)
	}
	manifest.Keys = keys
	manifest.Generation++
	return manifest, validateManifest(manifest)
}
