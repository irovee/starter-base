package moduleops

import (
	"context"
	"testing"
	"time"
)

type recurrenceStore struct{ schedules []RecurringSchedule }

func (store *recurrenceStore) UpsertSchedule(_ context.Context, schedule RecurringSchedule) error {
	store.schedules = append(store.schedules, schedule)
	return nil
}

func TestScheduleReconcilerMaterializesDeclaredScopes(t *testing.T) {
	store := &recurrenceStore{}
	reconciler, err := NewScheduleReconciler("notification", []JobDefinition{{
		Key: "delivery.retry", Timeout: time.Minute, Concurrency: ConcurrencyForbid,
		Retry:    RetryPolicy{MaxAttempts: 3, Backoff: time.Second, MaxBackoff: time.Minute},
		Schedule: &ScheduleDefinition{Cron: "*/5 * * * *", Timezone: "UTC", Scope: ScheduleScopeTenant, Misfire: MisfireRunOnce},
	}}, store)
	if err != nil {
		t.Fatal(err)
	}
	reconciler.now = func() time.Time { return time.Date(2026, 8, 1, 10, 1, 0, 0, time.UTC) }
	if err := reconciler.Reconcile(context.Background(), []ScheduleScopeBinding{{Type: ScheduleScopeTenant, Key: "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"}, {Type: ScheduleScopePartitioned, Key: "ignored"}}); err != nil {
		t.Fatal(err)
	}
	if len(store.schedules) != 1 {
		t.Fatalf("expected one schedule, got %d", len(store.schedules))
	}
	if got := store.schedules[0].NextRunAt; !got.Equal(time.Date(2026, 8, 1, 10, 5, 0, 0, time.UTC)) {
		t.Fatalf("unexpected next run: %s", got)
	}
	if got := store.schedules[0].Concurrency; got != ConcurrencyForbid {
		t.Fatalf("unexpected concurrency policy: %s", got)
	}
}

func TestValidateScheduleDefinitionRejectsInvalidCron(t *testing.T) {
	err := ValidateScheduleDefinition(ScheduleDefinition{Cron: "every day", Timezone: "UTC", Scope: ScheduleScopeGlobal, Misfire: MisfireSkip})
	if err == nil {
		t.Fatal("expected invalid cron error")
	}
}

func TestNextCronOccurrenceSupportsSixFieldCron(t *testing.T) {
	after := time.Date(2026, 8, 2, 10, 1, 0, 0, time.UTC)
	next, err := NextCronOccurrence("*/5 * * * * *", "UTC", after)
	if err != nil {
		t.Fatalf("NextCronOccurrence() error = %v", err)
	}
	want := time.Date(2026, 8, 2, 10, 1, 5, 0, time.UTC)
	if !next.Equal(want) {
		t.Fatalf("NextCronOccurrence() = %s, want %s", next, want)
	}
}

func TestResolveJobDefinitionsUsesEnvironmentOverrides(t *testing.T) {
	t.Setenv("AUTOMATION_MODE", "automatic")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_CRON", "0 */12 * * *")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_TIMEZONE", "Asia/Kolkata")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_ENABLED", "false")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_MISFIRE_POLICY", "skip")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_JITTER", "2s")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_TIMEOUT", "45s")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_MAX_ATTEMPTS", "7")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_RETRY_BACKOFF", "3s")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_MAX_BACKOFF", "30s")
	t.Setenv("NOTIFICATION_QUEUE_DELIVERY_CONCURRENCY", "allow")
	definitions, err := ResolveJobDefinitions("notification", []JobDefinition{{
		Key: "queue.delivery", Timeout: time.Minute, Concurrency: ConcurrencyForbid,
		Retry:    RetryPolicy{MaxAttempts: 3, Backoff: time.Second, MaxBackoff: time.Minute},
		Schedule: &ScheduleDefinition{Cron: "*/5 * * * * *", Timezone: "UTC", Scope: ScheduleScopeGlobal, Misfire: MisfireRunOnce},
	}})
	if err != nil {
		t.Fatal(err)
	}
	schedule := definitions[0].Schedule
	if schedule.Enabled || schedule.Cron != "0 */12 * * *" || schedule.Timezone != "Asia/Kolkata" || schedule.ConfigPrefix != "NOTIFICATION_QUEUE_DELIVERY" {
		t.Fatalf("unexpected resolved schedule: %+v", schedule)
	}
	if schedule.Misfire != MisfireSkip || schedule.Jitter != 2*time.Second || definitions[0].Timeout != 45*time.Second || definitions[0].Retry.MaxAttempts != 7 || definitions[0].Retry.Backoff != 3*time.Second || definitions[0].Retry.MaxBackoff != 30*time.Second || definitions[0].Concurrency != ConcurrencyAllow {
		t.Fatalf("unexpected resolved execution policy: %+v", definitions[0])
	}
}

func TestResolveJobDefinitionsManualModeDisablesSchedules(t *testing.T) {
	t.Setenv("AUTOMATION_MODE", "manual")
	definitions, err := ResolveJobDefinitions("inventory", []JobDefinition{{
		Key: "inventory.reservations.expire", Timeout: time.Minute, Concurrency: ConcurrencyForbid,
		Retry:    RetryPolicy{MaxAttempts: 3, Backoff: time.Second, MaxBackoff: time.Minute},
		Schedule: &ScheduleDefinition{Cron: "* * * * *", Timezone: "UTC", Scope: ScheduleScopeTenant, Misfire: MisfireRunOnce},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if definitions[0].Schedule.Enabled {
		t.Fatal("manual automation mode left recurring schedule enabled")
	}
}

func TestFixedDelaySchedule(t *testing.T) {
	after := time.Date(2026, 9, 15, 0, 0, 0, 123, time.UTC)
	for _, duration := range []time.Duration{250 * time.Millisecond, 90 * time.Second, 2 * time.Hour} {
		next, err := NextCronOccurrence("@every "+duration.String(), "UTC", after)
		if err != nil || !next.Equal(after.Add(duration)) {
			t.Fatalf("delay=%s next=%s error=%v", duration, next, err)
		}
	}
	for _, expression := range []string{"@every 0s", "@every -1s", "@every invalid", "@every 1s extra"} {
		if _, err := NextCronOccurrence(expression, "UTC", after); err == nil {
			t.Fatalf("accepted %s", expression)
		}
	}
}
