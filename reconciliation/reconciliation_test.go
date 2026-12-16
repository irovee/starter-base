package reconciliation

import (
	"context"
	"testing"
)

type reconciliationFixture struct {
	checkpoint           Checkpoint
	calls, discrepancies int
	certification        Certification
}

func (f *reconciliationFixture) LoadCheckpoint(context.Context, string, string, string) (Checkpoint, error) {
	checkpoint := f.checkpoint
	checkpoint.TenantID, checkpoint.RunID, checkpoint.Partition = "tenant", "run", "p"
	return checkpoint, nil
}
func (f *reconciliationFixture) SaveCheckpoint(_ context.Context, c Checkpoint) error {
	f.checkpoint = c
	return nil
}
func (f *reconciliationFixture) AppendDiscrepancies(_ context.Context, _ string, _ string, d []Discrepancy) error {
	f.discrepancies += len(d)
	return nil
}
func (f *reconciliationFixture) Certify(_ context.Context, c Certification) error {
	f.certification = c
	return nil
}
func (f *reconciliationFixture) ReconcilePartition(_ context.Context, c Checkpoint) (Result, error) {
	f.calls++
	if c.Cursor == "" {
		return Result{NextCursor: "next", SourceCount: 1, TargetCount: 0, SourceDigest: Digest("a"), TargetDigest: Digest("b"), Discrepancies: []Discrepancy{{Key: "1", Kind: "missing"}}}, nil
	}
	digest := Digest("complete")
	return Result{NextCursor: "done", Complete: true, SourceCount: 2, TargetCount: 2, SourceDigest: digest, TargetDigest: digest}, nil
}
func TestRestartableReconciliation(t *testing.T) {
	f := &reconciliationFixture{}
	runner, err := NewRunner(f, f)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := runner.RunPartition(context.Background(), "tenant", "run", "p")
	if err != nil {
		t.Fatal(err)
	}
	if cert.Certified || cert.SourceCount != 3 || cert.TargetCount != 2 || f.calls != 2 || f.discrepancies != 1 || f.checkpoint.Cursor != "done" {
		t.Fatalf("cert=%+v fixture=%+v", cert, f)
	}
}

func TestRestartedReconciliationRetainsCumulativeEvidence(t *testing.T) {
	digest := Digest("prior")
	f := &reconciliationFixture{checkpoint: Checkpoint{Cursor: "next", SourceCount: 2, TargetCount: 2, SourceDigest: digest, TargetDigest: digest}}
	runner, _ := NewRunner(f, f)
	cert, err := runner.RunPartition(context.Background(), "tenant", "run", "p")
	if err != nil {
		t.Fatal(err)
	}
	if !cert.Certified || cert.SourceCount != 4 || cert.TargetCount != 4 || cert.SourceDigest != cert.TargetDigest {
		t.Fatalf("cert=%+v", cert)
	}
}

// CWR-096: equal owner control totals certify with no unexplained difference.
func TestCoworkingRestaurantControlTotalsHaveNoUnexplainedDifferenceCWR096(t *testing.T) {
	digest := Digest("billing-credit", "wallet-lot", "shopping-capture", "inventory-consumption", "loyalty-grant")
	fixture := &reconciliationFixture{checkpoint: Checkpoint{Cursor: "next", SourceCount: 5, TargetCount: 5, SourceDigest: digest, TargetDigest: digest}}
	runner, err := NewRunner(fixture, fixture)
	if err != nil {
		t.Fatal(err)
	}
	certification, err := runner.RunPartition(context.Background(), "tenant", "cwr-096", "financial-lineage")
	if err != nil || !certification.Certified || certification.SourceCount != certification.TargetCount || certification.SourceDigest != certification.TargetDigest || fixture.discrepancies != 0 {
		t.Fatalf("certification=%#v discrepancies=%d err=%v", certification, fixture.discrepancies, err)
	}
}
