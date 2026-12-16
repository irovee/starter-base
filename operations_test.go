package base

import (
	eventsnoop "github.com/irovee/starter-base/events/noop"
	"github.com/irovee/starter-base/moduleops"
	"strings"
	"testing"
	"time"
)

func TestCombinedRuntimeRejectsWorkerOnlyRegistrations(t *testing.T) {
	app := NewApp(Config{})
	app.operations["auth"] = moduleops.Descriptor{Module: "auth", Jobs: []moduleops.JobDefinition{{Key: "auth.partner-onboarding"}, {Key: "auth.purge"}}}
	err := app.ValidateCombinedRuntime()
	if err == nil || !strings.Contains(err.Error(), "auth.partner-onboarding") || !strings.Contains(err.Error(), "auth.purge") {
		t.Fatalf("missing registrations not reported: %v", err)
	}
}

type outboxPolicyStore struct {
	moduleops.BackgroundStore
	moduleops.OutboxStore
}

func TestOutboxPolicyReplacesDefaultOnlyOnce(t *testing.T) {
	app := NewApp(Config{})
	app.backgroundWork["orders"] = &backgroundWorkPlan{store: outboxPolicyStore{}, registrations: []moduleops.JobRegistration{{Definition: moduleops.JobDefinition{Key: moduleops.OutboxPublishJobKey}, Handler: noopJobHandler{}}}}
	cfg := moduleops.OutboxDispatcherConfig{Name: "orders-outbox", WorkerID: "worker", PollInterval: time.Second, RetryBackoff: time.Second, BatchSize: 10, MaxAttempts: 3}
	if err := app.ConfigureOutbox("orders", cfg, eventsnoop.NewProvider().Publisher); err != nil {
		t.Fatal(err)
	}
	if len(app.backgroundWork["orders"].registrations) != 1 {
		t.Fatal("duplicate outbox registration")
	}
	if err := app.ConfigureOutbox("orders", cfg, eventsnoop.NewProvider().Publisher); err == nil {
		t.Fatal("duplicate policy accepted")
	}
}
