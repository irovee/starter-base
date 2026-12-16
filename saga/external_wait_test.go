package saga

import (
	"encoding/json"
	"testing"
	"time"
)

func TestExternalWaitAndFactRequireExactContracts(t *testing.T) {
	now := time.Now().UTC()
	wait := ExternalWait{CorrelationKey: "instance-1", EventType: "workflow.workflow.completed", EventVersion: 1, ExpectedDigest: "digest", Deadline: now.Add(time.Hour), Checkpoint: json.RawMessage(`{"proposal_id":"p"}`)}
	if err := wait.Validate(now); err != nil {
		t.Fatal(err)
	}
	wait.Deadline = now
	if err := wait.Validate(now); err == nil {
		t.Fatal("expected expired wait rejection")
	}
	fact := ExternalFact{EventID: "event-1", RunID: "run-1", StepKey: "review", CorrelationKey: "instance-1", EventType: "workflow.workflow.completed", EventVersion: 1, Digest: "digest", Outcome: ExternalSucceeded, Payload: json.RawMessage(`{"outcome":"approved"}`), OccurredAt: now}
	if err := fact.Validate(); err != nil {
		t.Fatal(err)
	}
	fact.Outcome = "unknown"
	if err := fact.Validate(); err == nil {
		t.Fatal("expected unknown outcome rejection")
	}
}
