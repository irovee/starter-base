// Package retention defines the non-destructive Base retention planning contract.
// It intentionally exposes no delete, anonymize, purge, or activation API.
package retention

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const ManifestVersionV1 = "base.retention.manifest/v1"
const ReceiptStatusDryRunOnly = "DRY_RUN_ONLY_DESTRUCTIVE_EXECUTION_DISABLED"

type EventTable string

const (
	EventOutbox EventTable = "event_outbox"
	EventInbox  EventTable = "event_inbox"
)

type LegalHoldMode string

const (
	LegalHoldNone       LegalHoldMode = "NONE"
	LegalHoldWholeBatch LegalHoldMode = "RETAIN_WHOLE_BATCH"
)

// EventContractSelector is a closed equality selector over Base-owned columns.
type EventContractSelector struct {
	Key            string     `json:"key"`
	Table          EventTable `json:"table"`
	EventType      string     `json:"event_type"`
	EventVersion   int        `json:"event_version"`
	RetentionClass string     `json:"retention_class"`
}

func (s EventContractSelector) Digest() (string, error) {
	n, err := s.normalized()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(n)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func (s EventContractSelector) normalized() (EventContractSelector, error) {
	s.Key = strings.TrimSpace(s.Key)
	s.EventType = strings.TrimSpace(s.EventType)
	s.RetentionClass = strings.TrimSpace(s.RetentionClass)
	if !identifier.MatchString(s.Key) || !eventType.MatchString(s.EventType) || !identifier.MatchString(s.RetentionClass) {
		return s, fmt.Errorf("retention selector key, event type, and retention class are invalid")
	}
	if s.Table != EventOutbox && s.Table != EventInbox {
		return s, fmt.Errorf("retention selector table %q is not Base-owned", s.Table)
	}
	if s.EventVersion < 1 {
		return s, fmt.Errorf("retention selector event version must be positive")
	}
	return s, nil
}

type Manifest struct {
	Version   string                  `json:"version"`
	Module    string                  `json:"module"`
	Selectors []EventContractSelector `json:"selectors"`
}

func (m Manifest) Validate() error              { _, err := m.normalized(); return err }
func (m Manifest) Canonical() (Manifest, error) { return m.normalized() }
func (m Manifest) Digest() (string, error) {
	n, err := m.normalized()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(n)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
func (m Manifest) normalized() (Manifest, error) {
	m.Version = strings.TrimSpace(m.Version)
	m.Module = strings.TrimSpace(m.Module)
	if m.Version != ManifestVersionV1 {
		return m, fmt.Errorf("retention manifest version must be %q", ManifestVersionV1)
	}
	if !identifier.MatchString(m.Module) {
		return m, fmt.Errorf("retention manifest module %q is invalid", m.Module)
	}
	if len(m.Selectors) < 1 || len(m.Selectors) > 100 {
		return m, fmt.Errorf("retention manifest requires 1 to 100 selectors")
	}
	keys, contracts := map[string]bool{}, map[string]bool{}
	normalized := make([]EventContractSelector, len(m.Selectors))
	for i, selector := range m.Selectors {
		s, err := selector.normalized()
		if err != nil {
			return m, fmt.Errorf("selector %d: %w", i, err)
		}
		contract := fmt.Sprintf("%s\x00%s\x00%d", s.Table, s.EventType, s.EventVersion)
		if keys[s.Key] || contracts[contract] {
			return m, fmt.Errorf("retention manifest contains a duplicate selector key or event contract")
		}
		keys[s.Key], contracts[contract] = true, true
		normalized[i] = s
	}
	sort.Slice(normalized, func(i, j int) bool { return normalized[i].Key < normalized[j].Key })
	m.Selectors = normalized
	return m, nil
}

type LegalHold struct {
	Mode       LegalHoldMode `json:"mode"`
	EvidenceID string        `json:"evidence_id"`
}
type PlanRequest struct {
	PlanID           string    `json:"plan_id"`
	TenantID         string    `json:"tenant_id"`
	Manifest         Manifest  `json:"manifest"`
	Cutoff           time.Time `json:"cutoff"`
	LegalHold        LegalHold `json:"legal_hold"`
	ExecutionEnabled bool      `json:"execution_enabled"`
}

func (r PlanRequest) Validate() error {
	if !opaqueID.MatchString(strings.TrimSpace(r.PlanID)) || !uuid.MatchString(strings.TrimSpace(r.TenantID)) || r.Cutoff.IsZero() {
		return fmt.Errorf("retention plan ID, tenant UUID, and cutoff are required")
	}
	if r.ExecutionEnabled {
		return fmt.Errorf("destructive retention execution is not authorized")
	}
	if err := r.Manifest.Validate(); err != nil {
		return err
	}
	switch r.LegalHold.Mode {
	case LegalHoldNone:
		if strings.TrimSpace(r.LegalHold.EvidenceID) != "" {
			return fmt.Errorf("legal-hold evidence requires whole-batch hold mode")
		}
	case LegalHoldWholeBatch:
		if !opaqueID.MatchString(strings.TrimSpace(r.LegalHold.EvidenceID)) {
			return fmt.Errorf("whole-batch legal hold requires evidence ID")
		}
	default:
		return fmt.Errorf("legal-hold mode %q is invalid", r.LegalHold.Mode)
	}
	return nil
}

func (r PlanRequest) Canonical() (PlanRequest, error) {
	if err := r.Validate(); err != nil {
		return r, err
	}
	m, err := r.Manifest.Canonical()
	if err != nil {
		return r, err
	}
	r.PlanID = strings.TrimSpace(r.PlanID)
	r.TenantID = strings.ToLower(strings.TrimSpace(r.TenantID))
	r.Manifest = m
	r.Cutoff = r.Cutoff.UTC()
	r.LegalHold.EvidenceID = strings.TrimSpace(r.LegalHold.EvidenceID)
	r.ExecutionEnabled = false
	return r, nil
}

func (r PlanRequest) CommandDigest() (string, error) {
	n, err := r.Canonical()
	if err != nil {
		return "", err
	}
	manifestDigest, err := n.Manifest.Digest()
	if err != nil {
		return "", err
	}
	payload := struct {
		PlanID, TenantID, Module, ManifestDigest string
		Cutoff                                   time.Time
		LegalHold                                LegalHold
		ExecutionEnabled                         bool
	}{n.PlanID, n.TenantID, n.Manifest.Module, manifestDigest, n.Cutoff, n.LegalHold, false}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type SelectorCount struct {
	SelectorKey    string `json:"selector_key"`
	SelectorDigest string `json:"selector_digest"`
	MatchingRows   int64  `json:"matching_rows"`
}
type PlanReceipt struct {
	PlanID, TenantID, Module, ManifestDigest, CommandDigest string
	Cutoff                                                  time.Time
	LegalHold                                               LegalHold
	Counts                                                  []SelectorCount
	TotalMatchingRows                                       int64
	Status                                                  string
	ExecutionEnabled                                        bool
	ReceiptDigest                                           string
	PlannedAt                                               time.Time
}

var (
	identifier = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	eventType  = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,126}$`)
	opaqueID   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,199}$`)
	uuid       = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}$`)
)
