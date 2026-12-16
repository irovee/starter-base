package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/irovee/starter-base/retention"
	"gorm.io/gorm"
)

// PlanRetention only reads event rows and appends planning evidence. Destructive
// execution is deliberately absent from this repository contract.
func (store *Store) PlanRetention(ctx context.Context, request retention.PlanRequest, now time.Time) (receipt retention.PlanReceipt, err error) {
	request, err = request.Canonical()
	if err != nil {
		return receipt, err
	}
	if now.IsZero() {
		return receipt, fmt.Errorf("retention planning time is required")
	}
	if request.Manifest.Module != store.module {
		return receipt, fmt.Errorf("retention manifest module does not match store module %q", store.module)
	}
	manifestDigest, _ := request.Manifest.Digest()
	commandDigest, _ := request.CommandDigest()
	receipt = retention.PlanReceipt{PlanID: request.PlanID, TenantID: request.TenantID, Module: request.Manifest.Module, ManifestDigest: manifestDigest, CommandDigest: commandDigest, Cutoff: request.Cutoff, LegalHold: request.LegalHold, Status: retention.ReceiptStatusDryRunOnly, PlannedAt: now.UTC()}
	err = store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		stored, found, e := loadRetentionReceipt(tx, receipt.TenantID, receipt.PlanID)
		if e != nil {
			return e
		}
		if found {
			if stored.CommandDigest != commandDigest {
				return fmt.Errorf("retention plan identity conflict for %q", receipt.PlanID)
			}
			if e = verifyRetentionMetadata(tx, request, manifestDigest); e != nil {
				return e
			}
			receipt = stored
			return nil
		}
		manifestJSON, _ := json.Marshal(request.Manifest)
		if e = tx.Exec(`INSERT INTO retention_rule_manifests(tenant_id,module_name,manifest_version,manifest_digest,manifest_json,execution_enabled,created_at) VALUES(?,?,?,?,?::jsonb,false,?) ON CONFLICT DO NOTHING`, receipt.TenantID, receipt.Module, request.Manifest.Version, manifestDigest, string(manifestJSON), now.UTC()).Error; e != nil {
			return e
		}
		var manifestCount int64
		if e = tx.Table("retention_rule_manifests").Where("tenant_id=? AND module_name=? AND manifest_digest=? AND manifest_version=? AND manifest_json=?::jsonb AND execution_enabled=false", receipt.TenantID, receipt.Module, manifestDigest, request.Manifest.Version, string(manifestJSON)).Count(&manifestCount).Error; e != nil || manifestCount != 1 {
			return fmt.Errorf("persisted retention manifest conflicts with canonical content")
		}
		for _, selector := range request.Manifest.Selectors {
			digest, _ := selector.Digest()
			if e = tx.Exec(`INSERT INTO retention_event_contract_rules(tenant_id,module_name,manifest_digest,selector_key,selector_digest,table_name,event_type,event_version,retention_class,created_at) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, receipt.TenantID, receipt.Module, manifestDigest, selector.Key, digest, selector.Table, selector.EventType, selector.EventVersion, selector.RetentionClass, now.UTC()).Error; e != nil {
				return e
			}
			var count int64
			if e = tx.Table("retention_event_contract_rules").Where("tenant_id=? AND module_name=? AND manifest_digest=? AND selector_key=? AND selector_digest=? AND table_name=? AND event_type=? AND event_version=? AND retention_class=?", receipt.TenantID, receipt.Module, manifestDigest, selector.Key, digest, selector.Table, selector.EventType, selector.EventVersion, selector.RetentionClass).Count(&count).Error; e != nil || count != 1 {
				return fmt.Errorf("persisted retention selector %q conflicts with canonical content", selector.Key)
			}
		}
		if request.LegalHold.Mode == retention.LegalHoldWholeBatch {
			if e = tx.Exec(`INSERT INTO retention_legal_holds(tenant_id,module_name,manifest_digest,evidence_id,mode,active,created_at) VALUES(?,?,?,?,?,true,?) ON CONFLICT DO NOTHING`, receipt.TenantID, receipt.Module, manifestDigest, request.LegalHold.EvidenceID, request.LegalHold.Mode, now.UTC()).Error; e != nil {
				return e
			}
			var count int64
			if e = tx.Table("retention_legal_holds").Where("tenant_id=? AND module_name=? AND manifest_digest=? AND evidence_id=? AND mode=? AND active=true", receipt.TenantID, receipt.Module, manifestDigest, request.LegalHold.EvidenceID, request.LegalHold.Mode).Count(&count).Error; e != nil || count != 1 {
				return fmt.Errorf("persisted legal hold conflicts with canonical content")
			}
		}
		if e = verifyRetentionMetadata(tx, request, manifestDigest); e != nil {
			return e
		}
		receipt, e = buildRetentionReceipt(request, receipt, tx)
		if e != nil {
			return e
		}
		counts, _ := json.Marshal(receipt.Counts)
		return tx.Exec(`INSERT INTO retention_dry_run_receipts(tenant_id,plan_id,module_name,manifest_digest,command_digest,cutoff,legal_hold_mode,legal_hold_evidence_id,selector_counts_json,total_matching_rows,status,execution_enabled,receipt_digest,planned_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,false,?,?)`, receipt.TenantID, receipt.PlanID, receipt.Module, manifestDigest, commandDigest, receipt.Cutoff, request.LegalHold.Mode, request.LegalHold.EvidenceID, string(counts), receipt.TotalMatchingRows, receipt.Status, receipt.ReceiptDigest, receipt.PlannedAt).Error
	})
	return receipt, err
}

func verifyRetentionMetadata(tx *gorm.DB, request retention.PlanRequest, manifestDigest string) error {
	manifestJSON, _ := json.Marshal(request.Manifest)
	var count int64
	if err := tx.Table("retention_rule_manifests").Where("tenant_id=? AND module_name=? AND manifest_digest=? AND manifest_version=? AND manifest_json=?::jsonb AND execution_enabled=false", request.TenantID, request.Manifest.Module, manifestDigest, request.Manifest.Version, string(manifestJSON)).Count(&count).Error; err != nil || count != 1 {
		return fmt.Errorf("persisted retention manifest conflicts with canonical content")
	}
	count = 0
	if err := tx.Table("retention_event_contract_rules").Where("tenant_id=? AND module_name=? AND manifest_digest=?", request.TenantID, request.Manifest.Module, manifestDigest).Count(&count).Error; err != nil || count != int64(len(request.Manifest.Selectors)) {
		return fmt.Errorf("persisted retention selector set conflicts with canonical content")
	}
	for _, selector := range request.Manifest.Selectors {
		digest, _ := selector.Digest()
		count = 0
		if err := tx.Table("retention_event_contract_rules").Where("tenant_id=? AND module_name=? AND manifest_digest=? AND selector_key=? AND selector_digest=? AND table_name=? AND event_type=? AND event_version=? AND retention_class=?", request.TenantID, request.Manifest.Module, manifestDigest, selector.Key, digest, selector.Table, selector.EventType, selector.EventVersion, selector.RetentionClass).Count(&count).Error; err != nil || count != 1 {
			return fmt.Errorf("persisted retention selector %q conflicts with canonical content", selector.Key)
		}
	}
	count = 0
	if request.LegalHold.Mode == retention.LegalHoldWholeBatch {
		if err := tx.Table("retention_legal_holds").Where("tenant_id=? AND module_name=? AND manifest_digest=? AND evidence_id=? AND mode=? AND active=true", request.TenantID, request.Manifest.Module, manifestDigest, request.LegalHold.EvidenceID, request.LegalHold.Mode).Count(&count).Error; err != nil || count != 1 {
			return fmt.Errorf("persisted legal hold conflicts with canonical content")
		}
	} else {
		if err := tx.Table("retention_legal_holds").Where("tenant_id=? AND module_name=? AND manifest_digest=?", request.TenantID, request.Manifest.Module, manifestDigest).Count(&count).Error; err != nil || count != 0 {
			return fmt.Errorf("unexpected persisted legal hold conflicts with canonical content")
		}
	}
	return nil
}

func loadRetentionReceipt(tx *gorm.DB, tenantID, planID string) (retention.PlanReceipt, bool, error) {
	var row struct {
		TenantID, PlanID, ModuleName, ManifestDigest, CommandDigest, LegalHoldMode, LegalHoldEvidenceID, Status, ReceiptDigest string
		Cutoff, PlannedAt                                                                                                      time.Time
		SelectorCountsJSON                                                                                                     []byte
		TotalMatchingRows                                                                                                      int64
		ExecutionEnabled                                                                                                       bool
	}
	err := tx.Table("retention_dry_run_receipts").Where("tenant_id=? AND plan_id=?", tenantID, planID).Take(&row).Error
	if err == gorm.ErrRecordNotFound {
		return retention.PlanReceipt{}, false, nil
	}
	if err != nil {
		return retention.PlanReceipt{}, false, err
	}
	var counts []retention.SelectorCount
	if err = json.Unmarshal(row.SelectorCountsJSON, &counts); err != nil {
		return retention.PlanReceipt{}, false, fmt.Errorf("decode stored retention counts: %w", err)
	}
	if row.ExecutionEnabled || row.Status != retention.ReceiptStatusDryRunOnly {
		return retention.PlanReceipt{}, false, fmt.Errorf("stored retention receipt is not dry-run only")
	}
	receipt := retention.PlanReceipt{PlanID: row.PlanID, TenantID: row.TenantID, Module: row.ModuleName, ManifestDigest: row.ManifestDigest, CommandDigest: row.CommandDigest, Cutoff: row.Cutoff.UTC(), LegalHold: retention.LegalHold{Mode: retention.LegalHoldMode(row.LegalHoldMode), EvidenceID: row.LegalHoldEvidenceID}, Counts: counts, TotalMatchingRows: row.TotalMatchingRows, Status: row.Status, ReceiptDigest: row.ReceiptDigest, PlannedAt: row.PlannedAt.UTC()}
	seen, total := map[string]bool{}, int64(0)
	for _, count := range counts {
		if count.MatchingRows < 0 || count.SelectorKey == "" || len(count.SelectorDigest) != 64 || seen[count.SelectorKey] {
			return retention.PlanReceipt{}, false, fmt.Errorf("stored retention receipt counts are invalid")
		}
		seen[count.SelectorKey] = true
		total += count.MatchingRows
	}
	if total != receipt.TotalMatchingRows {
		return retention.PlanReceipt{}, false, fmt.Errorf("stored retention receipt total conflicts with counts")
	}
	expected, e := retentionReceiptDigest(receipt)
	if e != nil || expected != receipt.ReceiptDigest {
		return retention.PlanReceipt{}, false, fmt.Errorf("stored retention receipt digest conflict")
	}
	return receipt, true, nil
}

func buildRetentionReceipt(request retention.PlanRequest, receipt retention.PlanReceipt, tx *gorm.DB) (retention.PlanReceipt, error) {
	for _, selector := range request.Manifest.Selectors {
		digest, _ := selector.Digest()
		var count int64
		var query *gorm.DB
		if selector.Table == retention.EventOutbox {
			query = tx.Table("event_outbox").Where("tenant_id=? AND event_type=? AND event_version=? AND created_at<=?", receipt.TenantID, selector.EventType, selector.EventVersion, receipt.Cutoff).Count(&count)
		} else {
			query = tx.Table("event_inbox").Where("tenant_id=? AND event_type=? AND event_version=? AND received_at<=?", receipt.TenantID, selector.EventType, selector.EventVersion, receipt.Cutoff).Count(&count)
		}
		if query.Error != nil {
			return receipt, query.Error
		}
		receipt.Counts = append(receipt.Counts, retention.SelectorCount{SelectorKey: selector.Key, SelectorDigest: digest, MatchingRows: count})
		receipt.TotalMatchingRows += count
	}
	sort.Slice(receipt.Counts, func(i, j int) bool { return receipt.Counts[i].SelectorKey < receipt.Counts[j].SelectorKey })
	digest, err := retentionReceiptDigest(receipt)
	receipt.ReceiptDigest = digest
	return receipt, err
}

func retentionReceiptDigest(receipt retention.PlanReceipt) (string, error) {
	payload := struct {
		PlanID, TenantID, Module, ManifestDigest, CommandDigest string
		Cutoff                                                  time.Time
		LegalHold                                               retention.LegalHold
		Counts                                                  []retention.SelectorCount
		Total                                                   int64
		Status                                                  string
		ExecutionEnabled                                        bool
		PlannedAt                                               time.Time
	}{receipt.PlanID, receipt.TenantID, receipt.Module, receipt.ManifestDigest, receipt.CommandDigest, receipt.Cutoff.UTC(), receipt.LegalHold, receipt.Counts, receipt.TotalMatchingRows, receipt.Status, false, receipt.PlannedAt.UTC()}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}
