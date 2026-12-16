package postgres

import (
	"context"
	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/retention"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestRetentionPlanningIsTenantScopedExactAndDryRunOnly(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	pg.ExecSQL(t, moduleops.PostgresRetentionPlanningSchemaUp())
	store, e := NewStore(pg.DB, Config{Module: "audit"})
	if e != nil {
		t.Fatal(e)
	}
	a, b := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", "01890f8e-7b6d-7cc0-88c4-dc0c0c073990"
	pg.ExecSQL(t, `INSERT INTO event_outbox(id,module_name,tenant_id,event_type,event_version,payload_json,status,created_at,updated_at) VALUES('a1','audit',?,'audit.event.accepted',1,'{}','published','2026-08-12','2026-08-12'),('a2','audit',?,'audit.event.accepted',2,'{}','published','2026-08-12','2026-08-12'),('b1','audit',?,'audit.event.accepted',1,'{}','published','2026-08-12','2026-08-12')`, a, a, b)
	r := retention.PlanRequest{PlanID: "plan-1", TenantID: a, Cutoff: time.Date(2026, 8, 13, 0, 0, 0, 0, time.UTC), Manifest: retention.Manifest{Version: retention.ManifestVersionV1, Module: "audit", Selectors: []retention.EventContractSelector{{Key: "accepted", Table: retention.EventOutbox, EventType: "audit.event.accepted", EventVersion: 1, RetentionClass: "immutable_audit_evidence"}}}, LegalHold: retention.LegalHold{Mode: retention.LegalHoldWholeBatch, EvidenceID: "audit-hold-1"}}
	receipt, e := store.PlanRetention(context.Background(), r, time.Date(2026, 8, 13, 1, 0, 0, 0, time.UTC))
	if e != nil {
		t.Fatal(e)
	}
	if receipt.TotalMatchingRows != 1 || receipt.ExecutionEnabled || receipt.Status != retention.ReceiptStatusDryRunOnly {
		t.Fatalf("unsafe receipt: %+v", receipt)
	}
	var rows int64
	pg.DB.Table("event_outbox").Count(&rows)
	if rows != 3 {
		t.Fatal("planning mutated rows")
	}
	pg.ExecSQL(t, `INSERT INTO event_outbox(id,module_name,tenant_id,event_type,event_version,payload_json,status,created_at,updated_at) VALUES('a3','audit',?,'audit.event.accepted',1,'{}','published','2026-08-12','2026-08-12')`, a)
	replay, e := store.PlanRetention(context.Background(), r, time.Date(2026, 8, 14, 1, 0, 0, 0, time.UTC))
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(replay, receipt) {
		t.Fatalf("replay changed after live rows changed: got %+v want %+v", replay, receipt)
	}
	changed := r
	changed.Cutoff = changed.Cutoff.Add(time.Hour)
	if _, e = store.PlanRetention(context.Background(), changed, time.Now()); e == nil || !strings.Contains(e.Error(), "identity conflict") {
		t.Fatalf("changed command: %v", e)
	}
	unsafe := r
	unsafe.PlanID = "unsafe"
	unsafe.ExecutionEnabled = true
	if _, e = store.PlanRetention(context.Background(), unsafe, time.Now()); e == nil {
		t.Fatal("execution accepted")
	}
	pg.ExecSQL(t, `UPDATE retention_rule_manifests SET manifest_json='{"version":"base.retention.manifest/v1","module":"audit","selectors":[]}'::jsonb WHERE tenant_id=?`, a)
	if _, e = store.PlanRetention(context.Background(), r, time.Now()); e == nil || !strings.Contains(e.Error(), "canonical content") {
		t.Fatalf("persisted drift was accepted: %v", e)
	}
	pg.ExecSQL(t, `UPDATE retention_rule_manifests SET manifest_json=?::jsonb WHERE tenant_id=?`, `{"version":"base.retention.manifest/v1","module":"audit","selectors":[{"key":"accepted","table":"event_outbox","event_type":"audit.event.accepted","event_version":1,"retention_class":"immutable_audit_evidence"}]}`, a)
	pg.ExecSQL(t, `UPDATE retention_dry_run_receipts SET total_matching_rows=99 WHERE tenant_id=? AND plan_id='plan-1'`, a)
	if _, e = store.PlanRetention(context.Background(), r, time.Now()); e == nil || !strings.Contains(e.Error(), "total conflicts") {
		t.Fatalf("receipt count drift accepted: %v", e)
	}
	pg.ExecSQL(t, `UPDATE retention_dry_run_receipts SET total_matching_rows=1, planned_at=planned_at+interval '1 second' WHERE tenant_id=? AND plan_id='plan-1'`, a)
	if _, e = store.PlanRetention(context.Background(), r, time.Now()); e == nil || !strings.Contains(e.Error(), "digest conflict") {
		t.Fatalf("receipt timestamp drift accepted: %v", e)
	}
}

func TestRetentionPlanningCountsInboxAndIsolatesTenantMetadata(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, _ := NewStore(pg.DB, Config{Module: "testing"})
	a, b := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", "01890f8e-7b6d-7cc0-88c4-dc0c0c073990"
	pg.ExecSQL(t, `INSERT INTO event_inbox(event_id,source_module,event_type,event_version,tenant_id,envelope_digest,payload_digest,status,received_at) VALUES('a','audit','audit.event.accepted',1,?,repeat('a',64),repeat('b',64),'completed','2026-08-12'),('b','audit','audit.event.accepted',1,?,repeat('c',64),repeat('d',64),'completed','2026-08-12')`, a, b)
	manifest := retention.Manifest{Version: " base.retention.manifest/v1 ", Module: " testing ", Selectors: []retention.EventContractSelector{{Key: " acceptance ", Table: retention.EventInbox, EventType: " audit.event.accepted ", EventVersion: 1, RetentionClass: " immutable_audit_evidence "}}}
	request := retention.PlanRequest{PlanID: " inbox-plan ", TenantID: a, Manifest: manifest, Cutoff: time.Date(2026, 8, 13, 0, 0, 0, 0, time.UTC), LegalHold: retention.LegalHold{Mode: retention.LegalHoldNone}}
	receipt, e := store.PlanRetention(context.Background(), request, time.Date(2026, 8, 13, 1, 0, 0, 0, time.UTC))
	if e != nil {
		t.Fatal(e)
	}
	if receipt.TotalMatchingRows != 1 {
		t.Fatalf("cross-tenant inbox count: %d", receipt.TotalMatchingRows)
	}
	var otherTenant int64
	pg.DB.Table("retention_dry_run_receipts").Where("tenant_id=?", b).Count(&otherTenant)
	if otherTenant != 0 {
		t.Fatal("planning metadata crossed tenant boundary")
	}
	var canonicalJSON string
	pg.DB.Table("retention_rule_manifests").Select("manifest_json::text").Where("tenant_id=?", a).Scan(&canonicalJSON)
	if strings.Contains(canonicalJSON, " testing ") || strings.Contains(canonicalJSON, " acceptance ") {
		t.Fatalf("raw unnormalized metadata persisted: %s", canonicalJSON)
	}
}

func TestRetentionPlanningRejectsConflictingExistingHoldAndExtraRule(t *testing.T) {
	// CWR-103: a legal hold fails closed before any destructive purge can be planned.
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, _ := NewStore(pg.DB, Config{Module: "audit"})
	tenant := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"
	manifest := retention.Manifest{Version: retention.ManifestVersionV1, Module: "audit", Selectors: []retention.EventContractSelector{{Key: "accepted", Table: retention.EventOutbox, EventType: "audit.event.accepted", EventVersion: 1, RetentionClass: "evidence"}}}
	first := retention.PlanRequest{PlanID: "held", TenantID: tenant, Manifest: manifest, Cutoff: time.Now().UTC(), LegalHold: retention.LegalHold{Mode: retention.LegalHoldWholeBatch, EvidenceID: "hold-1"}}
	if _, e := store.PlanRetention(context.Background(), first, time.Now()); e != nil {
		t.Fatal(e)
	}
	second := first
	second.PlanID = "none"
	second.LegalHold = retention.LegalHold{Mode: retention.LegalHoldNone}
	if _, e := store.PlanRetention(context.Background(), second, time.Now()); e == nil || !strings.Contains(e.Error(), "legal hold") {
		t.Fatalf("existing hold ignored: %v", e)
	}
	digest, _ := manifest.Digest()
	pg.ExecSQL(t, `INSERT INTO retention_event_contract_rules(tenant_id,module_name,manifest_digest,selector_key,selector_digest,table_name,event_type,event_version,retention_class,created_at) VALUES(?,?,?,'extra',repeat('a',64),'event_inbox','other.event',1,'evidence',now())`, tenant, "audit", digest)
	third := first
	third.PlanID = "extra"
	if _, e := store.PlanRetention(context.Background(), third, time.Now()); e == nil || !strings.Contains(e.Error(), "selector set") {
		t.Fatalf("extra selector ignored: %v", e)
	}
}
func TestRetentionPlanningSchemaApplyFailClosedDownAndReapply(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	pg.ExecSQL(t, moduleops.PostgresRetentionPlanningSchemaUp())
	if e := pg.DB.Exec(moduleops.PostgresRetentionPlanningSchemaDown()).Error; e != nil {
		t.Fatal(e)
	}
	pg.ExecSQL(t, moduleops.PostgresRetentionPlanningSchemaUp())
	pg.ExecSQL(t, `INSERT INTO retention_rule_manifests(tenant_id,module_name,manifest_version,manifest_digest,manifest_json,execution_enabled,created_at) VALUES('01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','audit','base.retention.manifest/v1',repeat('a',64),'{}',false,now())`)
	if pg.DB.Exec(moduleops.PostgresRetentionPlanningSchemaDown()).Error == nil {
		t.Fatal("down removed metadata")
	}
	var routines, triggers int64
	pg.DB.Raw(`SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace WHERE n.nspname=current_schema()`).Scan(&routines)
	pg.DB.Raw(`SELECT count(*) FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=current_schema() AND NOT t.tgisinternal`).Scan(&triggers)
	if routines != 0 || triggers != 0 {
		t.Fatalf("routines/triggers %d/%d", routines, triggers)
	}
}
