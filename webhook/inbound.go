package webhook

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrDuplicateReceipt = errors.New("provider callback receipt already reserved")

// InboundRequest contains only transport facts. Event identity is deliberately
// absent until the provider adapter has authenticated and decoded the payload.
type InboundRequest struct {
	Provider, ProviderAccount, Signature string
	Headers                              map[string]string
	ReceivedAt                           time.Time
	Payload                              []byte
}

type VerificationInput struct {
	Provider, ProviderAccount, Signature string
	Headers                              map[string]string
	ReceivedAt                           time.Time
	Payload                              []byte
}

type VerifiedCallback struct {
	EventID, EventType string
	EventVersion       int
	OccurredAt         time.Time
	Value              any
}

// Verifier authenticates the exact raw request before returning normalized
// event metadata. Implementations parse one documented provider shape only.
type Verifier interface {
	VerifyAndDecodeCallback(context.Context, VerificationInput) (VerifiedCallback, error)
}

type TenantResolution struct{ TenantID, ProviderAccountID string }
type TenantResolver interface {
	ResolveCallbackTenant(context.Context, string, string) (TenantResolution, error)
}

type Receipt struct {
	TenantID, Provider, ProviderAccountID, EventID, EventType, PayloadSHA256 string
	EventVersion                                                             int
	OccurredAt, ReceivedAt                                                   time.Time
}
type ReceiptReservation struct{ Duplicate bool }
type ReceiptStore interface {
	ReserveCallbackReceipt(context.Context, Receipt) (ReceiptReservation, error)
	CompleteCallbackReceipt(context.Context, Receipt) error
	FailCallbackReceipt(context.Context, Receipt, string) error
}
type InboundEvent struct {
	Receipt Receipt
	Payload []byte
	Value   any
}
type InboundHandler interface {
	HandleCallback(context.Context, InboundEvent) error
}
type DuplicateReconciler interface {
	ReconcileDuplicateCallback(context.Context, Receipt) error
}

type InboundConfig struct {
	MaxPayloadBytes int
	ReplayWindow    time.Duration
	Now             func() time.Time
}
type Ingestor struct {
	config     InboundConfig
	verifier   Verifier
	resolver   TenantResolver
	receipts   ReceiptStore
	handler    InboundHandler
	reconciler DuplicateReconciler
}

func NewIngestor(config InboundConfig, verifier Verifier, resolver TenantResolver, receipts ReceiptStore, handler InboundHandler, reconciler DuplicateReconciler) (*Ingestor, error) {
	if config.MaxPayloadBytes <= 0 || config.ReplayWindow <= 0 {
		return nil, errors.New("positive callback payload limit and replay window are required")
	}
	if verifier == nil || resolver == nil || receipts == nil || handler == nil {
		return nil, errors.New("callback verifier, tenant resolver, receipt store, and handler are required")
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	return &Ingestor{config: config, verifier: verifier, resolver: resolver, receipts: receipts, handler: handler, reconciler: reconciler}, nil
}

func (i *Ingestor) Ingest(ctx context.Context, request InboundRequest) (ReceiptReservation, error) {
	if err := i.validateTransport(request); err != nil {
		return ReceiptReservation{}, err
	}
	verified, err := i.verifier.VerifyAndDecodeCallback(ctx, VerificationInput{Provider: request.Provider, ProviderAccount: request.ProviderAccount, Signature: request.Signature, Headers: cloneHeaders(request.Headers), ReceivedAt: request.ReceivedAt, Payload: append([]byte(nil), request.Payload...)})
	if err != nil {
		return ReceiptReservation{}, fmt.Errorf("verify and decode provider callback: %w", err)
	}
	if err := i.validateVerified(verified); err != nil {
		return ReceiptReservation{}, err
	}
	resolution, err := i.resolver.ResolveCallbackTenant(ctx, request.Provider, request.ProviderAccount)
	if err != nil {
		return ReceiptReservation{}, fmt.Errorf("resolve provider callback tenant: %w", err)
	}
	if strings.TrimSpace(resolution.TenantID) == "" || strings.TrimSpace(resolution.ProviderAccountID) == "" {
		return ReceiptReservation{}, errors.New("callback tenant resolution is incomplete")
	}
	digest := sha256.Sum256(request.Payload)
	receipt := Receipt{TenantID: resolution.TenantID, Provider: request.Provider, ProviderAccountID: resolution.ProviderAccountID, EventID: verified.EventID, EventType: verified.EventType, EventVersion: verified.EventVersion, OccurredAt: verified.OccurredAt.UTC(), ReceivedAt: request.ReceivedAt.UTC(), PayloadSHA256: hex.EncodeToString(digest[:])}
	reservation, err := i.receipts.ReserveCallbackReceipt(ctx, receipt)
	if err != nil {
		return ReceiptReservation{}, fmt.Errorf("reserve provider callback receipt: %w", err)
	}
	if reservation.Duplicate {
		if i.reconciler != nil {
			if err := i.reconciler.ReconcileDuplicateCallback(ctx, receipt); err != nil {
				return reservation, fmt.Errorf("reconcile duplicate provider callback: %w", err)
			}
		}
		return reservation, ErrDuplicateReceipt
	}
	if err := i.handler.HandleCallback(ctx, InboundEvent{Receipt: receipt, Payload: append([]byte(nil), request.Payload...), Value: verified.Value}); err != nil {
		if recordErr := i.receipts.FailCallbackReceipt(ctx, receipt, "handler_failed"); recordErr != nil {
			return reservation, errors.Join(fmt.Errorf("handle provider callback: %w", err), fmt.Errorf("record callback failure: %w", recordErr))
		}
		return reservation, fmt.Errorf("handle provider callback: %w", err)
	}
	if err := i.receipts.CompleteCallbackReceipt(ctx, receipt); err != nil {
		return reservation, fmt.Errorf("complete provider callback receipt: %w", err)
	}
	return reservation, nil
}

func (i *Ingestor) validateTransport(r InboundRequest) error {
	if strings.TrimSpace(r.Provider) == "" || strings.TrimSpace(r.ProviderAccount) == "" || strings.TrimSpace(r.Signature) == "" || r.ReceivedAt.IsZero() {
		return errors.New("provider, provider account, signature, and received timestamp are required")
	}
	if len(r.Payload) == 0 || len(r.Payload) > i.config.MaxPayloadBytes {
		return fmt.Errorf("callback payload size %d is outside the permitted range", len(r.Payload))
	}
	return nil
}

func (i *Ingestor) validateVerified(v VerifiedCallback) error {
	if strings.TrimSpace(v.EventID) == "" || strings.TrimSpace(v.EventType) == "" || v.EventVersion <= 0 || v.OccurredAt.IsZero() {
		return errors.New("verified callback requires event id, event type, positive version, and occurrence timestamp")
	}
	now := i.config.Now().UTC()
	if v.OccurredAt.Before(now.Add(-i.config.ReplayWindow)) || v.OccurredAt.After(now.Add(i.config.ReplayWindow)) {
		return errors.New("provider callback timestamp is outside the replay window")
	}
	return nil
}

func cloneHeaders(headers map[string]string) map[string]string {
	copy := make(map[string]string, len(headers))
	for key, value := range headers {
		copy[key] = value
	}
	return copy
}
