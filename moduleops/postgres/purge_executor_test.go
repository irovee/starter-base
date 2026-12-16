package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/events/modulelifecycle"
	"github.com/irovee/starter-base/moduleops"
)

type retentionEvidenceStub struct {
	reference string
	decision  string
	err       error
}

type eligibilityEvaluatorStub struct {
	calls    int
	contexts []modulelifecycle.PurgeEligibilityContext
	decide   func(modulelifecycle.PurgeEligibilityContext) modulelifecycle.PurgeEligibilityDecision
}

func (stub *eligibilityEvaluatorStub) EvaluatePurgeEligibility(_ context.Context, input modulelifecycle.PurgeEligibilityContext) (modulelifecycle.PurgeEligibilityDecision, error) {
	stub.calls++
	stub.contexts = append(stub.contexts, input)
	return stub.decide(input), nil
}

func (stub retentionEvidenceStub) ResolveRetentionEvidence(context.Context, modulelifecycle.RetentionEvidenceRequest) (modulelifecycle.RetentionEvidence, error) {
	decision := stub.decision
	if decision == "" {
		decision = "retain"
	}
	return modulelifecycle.RetentionEvidence{Reference: stub.reference, Decision: decision, Disposition: "delete", DecisionDigest: "decision-digest", RetainUntil: time.Now().UTC().Add(24 * time.Hour)}, stub.err
}

func purgeTestStore(t *testing.T) (*Store, *dbtest.PostgresDB) {
	t.Helper()
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "crm", LeaseDuration: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return store, pg
}

func acceptTestPurge(t *testing.T, store *Store, request modulelifecycle.PurgeRequest, manifest modulelifecycle.PurgeManifest, now time.Time) {
	t.Helper()
	envelope, err := modulelifecycle.NewPurgeRequested(request, now)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := store.AcceptPurge(context.Background(), envelope, request, manifest, now)
	if err != nil {
		t.Fatal(err)
	}
	if !accepted {
		t.Fatal("purge was not accepted")
	}
}

func claimOnePurge(t *testing.T, store *Store, worker string, now time.Time) modulelifecycle.PurgeLease {
	t.Helper()
	leases, err := store.ClaimPurges(context.Background(), worker, now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 1 {
		t.Fatalf("claimed %d purge runs, want 1", len(leases))
	}
	return leases[0]
}

func TestPurgeDeleteBatchesResumeAndCompleteAtomically(t *testing.T) {
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_records (id text PRIMARY KEY, tenant_id text NOT NULL, value text NOT NULL)`)
	pg.ExecSQL(t, `INSERT INTO purge_records VALUES ('1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','a'),('2','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','b'),('3','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','c'),('4','01890f8e-7b6d-7cc0-88c4-dc0c0c073990','d')`)
	now := time.Now().UTC()
	request := modulelifecycle.PurgeRequest{JobID: "job-delete", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{{Key: "records", Table: "purge_records", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: modulelifecycle.PurgeDelete}}}
	acceptTestPurge(t, store, request, manifest, now)
	lease := claimOnePurge(t, store, "worker-1", now)
	first, err := store.ExecutePurgeBatch(context.Background(), lease, 2, modulelifecycle.PurgeExecutionDependencies{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if first.RunCompleted || first.ProcessedRows != 2 || first.AffectedRows != 2 {
		t.Fatalf("unexpected first batch: %+v", first)
	}
	lease = claimOnePurge(t, store, "worker-1", now)
	last, err := store.ExecutePurgeBatch(context.Background(), lease, 2, modulelifecycle.PurgeExecutionDependencies{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !last.RunCompleted || last.AffectedRows != 1 {
		t.Fatalf("unexpected final batch: %+v", last)
	}
	var remaining, completions int64
	pg.DB.Table("purge_records").Where("tenant_id = ?", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f").Count(&remaining)
	pg.DB.Table("event_outbox").Where("id = ?", "job-delete:completed").Count(&completions)
	if remaining != 0 || completions != 1 {
		t.Fatalf("remaining=%d completions=%d", remaining, completions)
	}
}

func TestPurgeDuplicateConflictAndSkipLocked(t *testing.T) {
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_duplicate_records (id text PRIMARY KEY, tenant_id text NOT NULL)`)
	now := time.Now().UTC()
	request := modulelifecycle.PurgeRequest{JobID: "job-duplicate", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{{Key: "records", Table: "purge_duplicate_records", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: modulelifecycle.PurgeDelete}}}
	envelope, _ := modulelifecycle.NewPurgeRequested(request, now)
	accepted, err := store.AcceptPurge(context.Background(), envelope, request, manifest, now)
	if err != nil || !accepted {
		t.Fatalf("first acceptance: accepted=%v err=%v", accepted, err)
	}
	accepted, err = store.AcceptPurge(context.Background(), envelope, request, manifest, now)
	if err != nil || accepted {
		t.Fatalf("duplicate acceptance: accepted=%v err=%v", accepted, err)
	}
	conflict := envelope
	conflict.SourceModule = "other"
	if _, err := store.AcceptPurge(context.Background(), conflict, request, manifest, now); err == nil {
		t.Fatal("expected inbox identity conflict")
	}
	tx := pg.DB.Begin()
	if err := tx.Exec(`SELECT id FROM module_purge_runs WHERE id = ? FOR UPDATE`, request.JobID).Error; err != nil {
		t.Fatal(err)
	}
	leases, err := store.ClaimPurges(context.Background(), "worker-2", now, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 0 {
		t.Fatalf("SKIP LOCKED claimed %d runs", len(leases))
	}
	tx.Rollback()
}

func TestPurgeAnonymizeAndRetainWithEvidence(t *testing.T) {
	// CWR-104: purge anonymizes disposable personal data while immutable financial evidence is retained for restoration and verification.
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_people (id text PRIMARY KEY, tenant_id text NOT NULL, email text, name text NOT NULL)`)
	pg.ExecSQL(t, `CREATE TABLE purge_ledger (id text PRIMARY KEY, tenant_id text NOT NULL, amount integer NOT NULL, occurred_at timestamptz NOT NULL)`)
	pg.ExecSQL(t, `INSERT INTO purge_people VALUES ('1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','a@example.test','Alice'),('2','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','b@example.test','Bob')`)
	pg.ExecSQL(t, `INSERT INTO purge_ledger VALUES ('1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f',10,now()),('2','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f',20,now())`)
	now := time.Now().UTC()
	request := modulelifecycle.PurgeRequest{JobID: "job-policy", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{
		{Key: "people", Table: "purge_people", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Order: 1, Disposition: modulelifecycle.PurgeAnonymize, AnonymizeColumns: []modulelifecycle.AnonymizeColumn{{Column: "email", SetNull: true}, {Column: "name", Replacement: "redacted"}}},
		{Key: "ledger", Table: "purge_ledger", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Order: 2, Disposition: modulelifecycle.PurgeRetainWithEvidence, RetentionClass: "tax_record", RetentionAnchorColumn: "occurred_at", AfterRetentionDisposition: modulelifecycle.PurgeDelete},
	}}
	acceptTestPurge(t, store, request, manifest, now)
	lease := claimOnePurge(t, store, "worker", now)
	if _, err := store.ExecutePurgeBatch(context.Background(), lease, 100, modulelifecycle.PurgeExecutionDependencies{Retention: retentionEvidenceStub{reference: "audit:evidence-1"}}, now); err != nil {
		t.Fatal(err)
	}
	lease = claimOnePurge(t, store, "worker", now)
	result, err := store.ExecutePurgeBatch(context.Background(), lease, 100, modulelifecycle.PurgeExecutionDependencies{Retention: retentionEvidenceStub{reference: "audit:evidence-1"}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !result.RunCompleted {
		t.Fatal("policy purge did not complete")
	}
	var unchanged, anonymized int64
	pg.DB.Table("purge_ledger").Where("tenant_id = ?", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f").Count(&unchanged)
	pg.DB.Table("purge_people").Where("tenant_id = ? AND email IS NULL AND name = 'redacted'", "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f").Count(&anonymized)
	if unchanged != 2 || anonymized != 2 {
		t.Fatalf("retained=%d anonymized=%d", unchanged, anonymized)
	}
}

func TestPurgeRetainIndefinitelyNeverDisposesEvidence(t *testing.T) {
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_permanent_evidence (id text PRIMARY KEY, tenant_id text NOT NULL, occurred_at timestamptz NOT NULL)`)
	pg.ExecSQL(t, `INSERT INTO purge_permanent_evidence VALUES ('1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f',now())`)
	now := time.Now().UTC()
	request := modulelifecycle.PurgeRequest{JobID: "job-indefinite", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{{Key: "permanent_evidence", Table: "purge_permanent_evidence", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: modulelifecycle.PurgeRetainIndefinitely, RetentionClass: "certification_evidence", RetentionAnchorColumn: "occurred_at"}}}
	if err := manifest.Validate(); err != nil {
		t.Fatal(err)
	}
	acceptTestPurge(t, store, request, manifest, now)
	lease := claimOnePurge(t, store, "worker", now)
	result, err := store.ExecutePurgeBatch(context.Background(), lease, 100, modulelifecycle.PurgeExecutionDependencies{Retention: retentionEvidenceStub{reference: "audit:indefinite-1"}}, now)
	if err != nil || !result.RunCompleted {
		t.Fatalf("indefinite retention result=%+v err=%v", result, err)
	}
	var rows, retained int64
	pg.DB.Table("purge_permanent_evidence").Count(&rows)
	pg.DB.Table("module_purge_runs").Select("retained_rows").Where("id = ?", request.JobID).Scan(&retained)
	if rows != 1 || retained != 1 {
		t.Fatalf("rows=%d retained=%d", rows, retained)
	}

	request.JobID = "job-indefinite-dispose"
	acceptTestPurge(t, store, request, manifest, now)
	lease = claimOnePurge(t, store, "worker", now)
	if _, err := store.ExecutePurgeBatch(context.Background(), lease, 100, modulelifecycle.PurgeExecutionDependencies{Retention: retentionEvidenceStub{reference: "audit:indefinite-2", decision: "dispose"}}, now); err == nil || !strings.Contains(err.Error(), "indefinite retention cannot be disposed") {
		t.Fatalf("dispose decision did not fail closed: %v", err)
	}
	pg.DB.Table("purge_permanent_evidence").Count(&rows)
	if rows != 1 {
		t.Fatalf("dispose decision mutated rows=%d", rows)
	}
}

func TestPurgeEligibilityDeletesInactiveAndRetainsFinancialEvidence(t *testing.T) {
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_inactive_resources (id text PRIMARY KEY, tenant_id text NOT NULL)`)
	pg.ExecSQL(t, `CREATE TABLE purge_financial_resources (id text PRIMARY KEY, tenant_id text NOT NULL)`)
	pg.ExecSQL(t, `INSERT INTO purge_inactive_resources VALUES ('inactive-1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f')`)
	pg.ExecSQL(t, `INSERT INTO purge_financial_resources VALUES ('financial-1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f')`)
	evaluator := &eligibilityEvaluatorStub{decide: func(input modulelifecycle.PurgeEligibilityContext) modulelifecycle.PurgeEligibilityDecision {
		if input.ResourceKey == "inactive_resources" {
			return modulelifecycle.PurgeEligibilityDecision{Eligible: true}
		}
		return modulelifecycle.PurgeEligibilityDecision{RetainWithEvidence: true, BlockedReason: "financial retention applies", EvidenceRefs: []string{"owner:financial-1"}}
	}}
	auditCalls := 0
	registry, err := modulelifecycle.NewPurgeEligibilityRegistry(map[string]modulelifecycle.PurgeEligibilityEvaluator{"resource_state": evaluator}, modulelifecycle.PurgeEligibilityAuditHookFunc(func(_ context.Context, evaluation modulelifecycle.PurgeEligibilityEvaluation) (string, error) {
		auditCalls++
		return "audit:" + evaluation.Context.ResourceKey, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 8, 11, 0, 0, 0, 0, time.UTC)
	request := modulelifecycle.PurgeRequest{JobID: "job-eligibility", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{
		{Key: "inactive_resources", Table: "purge_inactive_resources", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Order: 1, Disposition: modulelifecycle.PurgeDelete, EligibilityPolicy: "resource_state"},
		{Key: "financial_resources", Table: "purge_financial_resources", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Order: 2, Disposition: modulelifecycle.PurgeDelete, EligibilityPolicy: "resource_state"},
	}}
	if err := manifest.ValidateWithEligibility(registry); err != nil {
		t.Fatal(err)
	}
	acceptTestPurge(t, store, request, manifest, now)
	for step := 0; step < 2; step++ {
		lease := claimOnePurge(t, store, "worker", now)
		if _, err := store.ExecutePurgeBatch(context.Background(), lease, 100, modulelifecycle.PurgeExecutionDependencies{Eligibility: registry}, now); err != nil {
			t.Fatal(err)
		}
	}
	var inactive, financial int64
	pg.DB.Table("purge_inactive_resources").Count(&inactive)
	pg.DB.Table("purge_financial_resources").Count(&financial)
	if inactive != 0 || financial != 1 || evaluator.calls != 2 || auditCalls != 2 {
		t.Fatalf("inactive=%d financial=%d evaluator_calls=%d audit_calls=%d", inactive, financial, evaluator.calls, auditCalls)
	}
	if evaluator.contexts[0].TenantID.String() != request.TenantID || evaluator.contexts[0].ResourceKey != "inactive_resources" || !evaluator.contexts[0].Cutoff.Equal(request.DueAt) {
		t.Fatalf("untrusted eligibility context: %+v", evaluator.contexts[0])
	}
	var evidenceJSON string
	if err := pg.DB.Table("module_purge_steps").Select("eligibility_evidence_json::text").Where("run_id = ? AND step_key = ?", request.JobID, "financial_resources").Scan(&evidenceJSON).Error; err != nil || !strings.Contains(evidenceJSON, "owner:financial-1") || !strings.Contains(evidenceJSON, "audit:financial_resources") {
		t.Fatalf("financial eligibility evidence=%q err=%v", evidenceJSON, err)
	}
}

func TestPurgeEligibilityMissingPolicyFailsBeforeMutation(t *testing.T) {
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_guarded_resources (id text PRIMARY KEY, tenant_id text NOT NULL)`)
	pg.ExecSQL(t, `INSERT INTO purge_guarded_resources VALUES ('guarded-1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f')`)
	now := time.Now().UTC()
	request := modulelifecycle.PurgeRequest{JobID: "job-missing-policy", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{{Key: "guarded_resources", Table: "purge_guarded_resources", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: modulelifecycle.PurgeDelete, EligibilityPolicy: "missing_owner_policy"}}}
	if err := manifest.ValidateWithEligibility(nil); err == nil {
		t.Fatal("manifest accepted missing eligibility evaluator")
	}
	acceptTestPurge(t, store, request, manifest, now)
	lease := claimOnePurge(t, store, "worker", now)
	if _, err := store.ExecutePurgeBatch(context.Background(), lease, 100, modulelifecycle.PurgeExecutionDependencies{}, now); err == nil {
		t.Fatal("executor accepted missing eligibility evaluator")
	}
	var rows int64
	pg.DB.Table("purge_guarded_resources").Count(&rows)
	if rows != 1 {
		t.Fatalf("missing evaluator mutated rows=%d", rows)
	}
}

func TestPurgeOutboxFailureRollsBackFinalBatch(t *testing.T) {
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_atomic_records (id text PRIMARY KEY, tenant_id text NOT NULL)`)
	pg.ExecSQL(t, `INSERT INTO purge_atomic_records VALUES ('1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f')`)
	now := time.Now().UTC()
	request := modulelifecycle.PurgeRequest{JobID: "job-atomic", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{{Key: "records", Table: "purge_atomic_records", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: modulelifecycle.PurgeDelete}}}
	acceptTestPurge(t, store, request, manifest, now)
	pg.ExecSQL(t, `INSERT INTO event_outbox (id,module_name,tenant_id,event_type,event_version,aggregate_id,payload_json,metadata_json,status) VALUES ('job-atomic:completed','crm','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','conflict',1,'other','{}','{}','pending')`)
	lease := claimOnePurge(t, store, "worker", now)
	if _, err := store.ExecutePurgeBatch(context.Background(), lease, 100, modulelifecycle.PurgeExecutionDependencies{}, now); err == nil {
		t.Fatal("expected conflicting outbox failure")
	}
	var rows int64
	pg.DB.Table("purge_atomic_records").Count(&rows)
	if rows != 1 {
		t.Fatalf("final data batch was not rolled back: rows=%d", rows)
	}
}

func TestPurgeRetriesResumeAndEmitFailureAfterExhaustion(t *testing.T) {
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_retention_failure (id text PRIMARY KEY, tenant_id text NOT NULL, occurred_at timestamptz NOT NULL)`)
	pg.ExecSQL(t, `INSERT INTO purge_retention_failure VALUES ('1','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f',now())`)
	now := time.Now().UTC()
	request := modulelifecycle.PurgeRequest{JobID: "job-failed", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{{Key: "ledger", Table: "purge_retention_failure", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: modulelifecycle.PurgeRetainWithEvidence, RetentionClass: "legal_hold", RetentionAnchorColumn: "occurred_at", AfterRetentionDisposition: modulelifecycle.PurgeDelete}}}
	acceptTestPurge(t, store, request, manifest, now)
	for attempt := 1; attempt <= 2; attempt++ {
		lease := claimOnePurge(t, store, "worker", now)
		_, err := store.ExecutePurgeBatch(context.Background(), lease, 100, modulelifecycle.PurgeExecutionDependencies{Retention: retentionEvidenceStub{err: errors.New("policy unavailable")}}, now)
		if err == nil {
			t.Fatal("expected retention failure")
		}
		if err := store.FailPurgeBatch(context.Background(), lease, now, now, 2, err.Error()); err != nil {
			t.Fatal(err)
		}
	}
	var failedEvents int64
	pg.DB.Table("event_outbox").Where("id = ? AND event_type = ?", "job-failed:failed", modulelifecycle.PurgeFailedEventType).Count(&failedEvents)
	if failedEvents != 1 {
		t.Fatalf("failed events=%d, want 1", failedEvents)
	}
}

func TestPurgeLeaseConflictRejectsStaleWorker(t *testing.T) {
	store, pg := purgeTestStore(t)
	pg.ExecSQL(t, `CREATE TABLE purge_conflict_records (id text PRIMARY KEY, tenant_id text NOT NULL)`)
	now := time.Now().UTC()
	request := modulelifecycle.PurgeRequest{JobID: "job-conflict", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", AppID: "app-1", ModuleKey: "crm", DueAt: now}
	manifest := modulelifecycle.PurgeManifest{Module: "crm", Version: "1", Steps: []modulelifecycle.PurgeStep{{Key: "records", Table: "purge_conflict_records", Scope: modulelifecycle.PurgeTenantScope, ScopeColumn: "tenant_id", CursorColumns: []string{"id"}, Disposition: modulelifecycle.PurgeDelete}}}
	acceptTestPurge(t, store, request, manifest, now)
	lease := claimOnePurge(t, store, "worker", now)
	lease.WorkerID = "stale-worker"
	if _, err := store.ExecutePurgeBatch(context.Background(), lease, 10, modulelifecycle.PurgeExecutionDependencies{}, now); err == nil {
		t.Fatal("expected lease ownership conflict")
	}
}
