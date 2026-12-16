package webhook

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	HeaderDeliveryID   = "X-Webhook-Delivery-ID"
	HeaderEventType    = "X-Webhook-Event"
	HeaderEventVersion = "X-Webhook-Event-Version"
	HeaderTimestamp    = "X-Webhook-Timestamp"
	HeaderSignature    = "X-Webhook-Signature"
)

// Delivery is the protocol envelope passed to a module-owned dispatcher.
type Delivery struct {
	ID           string
	Endpoint     string
	EventType    string
	EventVersion int
	Payload      []byte
}

func (d Delivery) Validate() error {
	if strings.TrimSpace(d.ID) == "" || strings.TrimSpace(d.EventType) == "" || d.EventVersion <= 0 {
		return errors.New("delivery id, event type, and positive event version are required")
	}
	endpoint, err := url.Parse(strings.TrimSpace(d.Endpoint))
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") {
		return errors.New("webhook endpoint must be an absolute http or https URL")
	}
	if endpoint.Scheme == "http" {
		host := endpoint.Hostname()
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return errors.New("non-local webhook endpoints must use https")
		}
	}
	return nil
}

// Dispatcher performs one delivery attempt. Durable retries belong to moduleops.
type Dispatcher interface {
	Dispatch(context.Context, Delivery, map[string]string) error
}

// Signer signs and verifies exact webhook payload bytes.
type Signer interface {
	Sign([]byte, []byte, time.Time) (string, error)
	Verify([]byte, []byte, time.Time, string, time.Time, time.Duration) error
}

// HMACSHA256Signer implements the v1 webhook signature protocol.
type HMACSHA256Signer struct{}

func (HMACSHA256Signer) Sign(secret, payload []byte, timestamp time.Time) (string, error) {
	if len(secret) == 0 || timestamp.IsZero() {
		return "", errors.New("webhook secret and timestamp are required")
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(canonicalPayload(timestamp, payload))
	return "v1=" + hex.EncodeToString(mac.Sum(nil)), nil
}

func (s HMACSHA256Signer) Verify(secret, payload []byte, timestamp time.Time, signature string, now time.Time, maxSkew time.Duration) error {
	if maxSkew < 0 {
		return errors.New("webhook max clock skew must not be negative")
	}
	if maxSkew > 0 && now.IsZero() {
		return errors.New("current time is required when webhook clock skew is enforced")
	}
	if maxSkew > 0 && (timestamp.Before(now.Add(-maxSkew)) || timestamp.After(now.Add(maxSkew))) {
		return errors.New("webhook timestamp is outside the allowed clock skew")
	}
	expected, err := s.Sign(secret, payload, timestamp)
	if err != nil {
		return err
	}
	if !hmac.Equal([]byte(expected), []byte(signature)) {
		return errors.New("webhook signature is invalid")
	}
	return nil
}

// SignedHeaders returns the standard immutable headers for one delivery attempt.
func SignedHeaders(delivery Delivery, timestamp time.Time, signature string) (map[string]string, error) {
	if err := delivery.Validate(); err != nil {
		return nil, err
	}
	if timestamp.IsZero() || !strings.HasPrefix(signature, "v1=") {
		return nil, errors.New("webhook timestamp and v1 signature are required")
	}
	return map[string]string{
		HeaderDeliveryID:   delivery.ID,
		HeaderEventType:    delivery.EventType,
		HeaderEventVersion: strconv.Itoa(delivery.EventVersion),
		HeaderTimestamp:    strconv.FormatInt(timestamp.UTC().Unix(), 10),
		HeaderSignature:    signature,
	}, nil
}

func canonicalPayload(timestamp time.Time, payload []byte) []byte {
	prefix := []byte(fmt.Sprintf("%d.", timestamp.UTC().Unix()))
	return append(prefix, payload...)
}
