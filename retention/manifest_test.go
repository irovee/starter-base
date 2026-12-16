package retention

import (
	"testing"
	"time"
)

func validManifest() Manifest {
	return Manifest{Version: ManifestVersionV1, Module: "audit", Selectors: []EventContractSelector{{Key: "acceptance", Table: EventOutbox, EventType: "audit.event.accepted", EventVersion: 1, RetentionClass: "immutable_audit_evidence"}}}
}
func TestManifestDigestCanonicalizesSelectorOrder(t *testing.T) {
	a := validManifest()
	a.Selectors = append(a.Selectors, EventContractSelector{Key: "receipt", Table: EventInbox, EventType: "testing.run.completed", EventVersion: 1, RetentionClass: "testing_evidence"})
	b := a
	b.Selectors = []EventContractSelector{a.Selectors[1], a.Selectors[0]}
	da, e := a.Digest()
	if e != nil {
		t.Fatal(e)
	}
	db, e := b.Digest()
	if e != nil {
		t.Fatal(e)
	}
	if da != db {
		t.Fatal("selector order changed digest")
	}
}
func TestManifestRejectsOpenEndedOrDuplicateSelectors(t *testing.T) {
	for name, mutate := range map[string]func(*Manifest){"unknown table": func(m *Manifest) { m.Selectors[0].Table = "customer_rows" }, "invalid event": func(m *Manifest) { m.Selectors[0].EventType = "x' OR true--" }, "zero version": func(m *Manifest) { m.Selectors[0].EventVersion = 0 }, "duplicate contract": func(m *Manifest) { d := m.Selectors[0]; d.Key = "other"; m.Selectors = append(m.Selectors, d) }} {
		t.Run(name, func(t *testing.T) {
			m := validManifest()
			mutate(&m)
			if m.Validate() == nil {
				t.Fatal("expected strict validation failure")
			}
		})
	}
}
func TestPlanRequestFailsClosedForExecutionAndIncompleteHold(t *testing.T) {
	r := PlanRequest{PlanID: "plan-1", TenantID: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f", Manifest: validManifest()}
	if r.Validate() == nil {
		t.Fatal("missing cutoff accepted")
	}
	r.Cutoff = time.Date(2026, 8, 13, 1, 2, 3, 0, time.UTC)
	r.ExecutionEnabled = true
	if r.Validate() == nil {
		t.Fatal("execution accepted")
	}
	r.ExecutionEnabled = false
	r.LegalHold = LegalHold{Mode: LegalHoldWholeBatch}
	if r.Validate() == nil {
		t.Fatal("hold without evidence accepted")
	}
}
