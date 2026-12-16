package moduleops

import (
	"testing"
	"time"
)

func TestUnavailableDeclarationsRemainExplicit(t *testing.T) {
	def := JobDefinition{Key: "site.export.build", Timeout: time.Minute, Concurrency: ConcurrencyForbid, Retry: RetryPolicy{MaxAttempts: 1}}
	if _, _, err := ComposeRegistrations(JobRegistration{Definition: def}); err == nil {
		t.Fatal("missing enabled handler accepted")
	}
	def.Availability = JobUnavailable
	if _, _, err := ComposeRegistrations(JobRegistration{Definition: def}); err == nil {
		t.Fatal("missing reason accepted")
	}
	def.ReasonCode = "job.not_implemented"
	def.Reason = "No handler exists."
	if _, _, err := ComposeRegistrations(JobRegistration{Definition: def}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ComposeRegistrations(JobRegistration{Definition: def}, JobRegistration{Definition: def}); err == nil {
		t.Fatal("duplicate unavailable job accepted")
	}
}
func TestHeldJobsRequireExplicitRecovery(t *testing.T) {
	job := JobSummary{Kind: "one_off", JobKey: "site.export.build", Status: "pending", ExecutionHeld: true, Availability: JobUnavailable}
	actions := JobActions(job)
	if len(actions) != 1 || actions[0] != "cancel" {
		t.Fatalf("unavailable actions=%v", actions)
	}
	job.Availability = JobRegistered
	actions = JobActions(job)
	if len(actions) != 2 || actions[0] != "resume" || actions[1] != "cancel" {
		t.Fatalf("held actions=%v", actions)
	}
}
