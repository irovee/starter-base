package events

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Digest returns the stable SHA-256 digest of the exact logical envelope.
func Digest(envelope Envelope) (string, error) {
	raw, err := json.Marshal(envelope)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

// PayloadDigest returns the stable SHA-256 digest of event data only.
func PayloadDigest(envelope Envelope) (string, error) {
	raw, err := json.Marshal(envelope.Data)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
