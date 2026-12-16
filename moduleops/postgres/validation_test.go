package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/irovee/starter-base/moduleops"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestUpsertScheduleSQLPlaceholderCount(t *testing.T) {
	const argumentCount = 25
	if got := strings.Count(upsertScheduleSQL, "?"); got != argumentCount {
		t.Fatalf("upsert schedule placeholders=%d, arguments=%d", got, argumentCount)
	}
}

func newValidationTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := gorm.Open(gormpostgres.New(gormpostgres.Config{
		DSN: "host=localhost user=moduleops dbname=moduleops sslmode=disable",
	}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("open dry-run database: %v", err)
	}
	store, err := NewStore(db, Config{Module: "testing"})
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	return store
}

func TestNewStoreValidatesConfiguration(t *testing.T) {
	if _, err := NewStore(nil, Config{Module: "testing"}); err == nil {
		t.Fatal("expected nil database to fail")
	}
	db := newValidationTestStore(t).db
	if _, err := NewStore(db, Config{Module: "Invalid Module"}); err == nil {
		t.Fatal("expected invalid module key to fail")
	}
	if _, err := NewStore(db, Config{Module: "testing", LeaseDuration: -time.Second}); err == nil {
		t.Fatal("expected negative lease duration to fail")
	}
}

func TestOutboxRejectsInvalidOperationalTimestamps(t *testing.T) {
	store := newValidationTestStore(t)
	lease := moduleops.OutboxLease{ID: "event-1", WorkerID: "worker-1", Attempt: 1}
	now := time.Now().UTC()

	if _, err := store.ClaimOutbox(context.Background(), "worker-1", time.Time{}, 1); err == nil {
		t.Fatal("expected zero claim time to fail")
	}
	if err := store.MarkOutboxPublished(context.Background(), lease, time.Time{}); err == nil {
		t.Fatal("expected zero publish time to fail")
	}
	if err := store.MarkOutboxFailed(context.Background(), lease, time.Time{}, now, "failed"); err == nil {
		t.Fatal("expected zero failure time to fail")
	}
	if err := store.MarkOutboxFailed(context.Background(), lease, now, time.Time{}, "failed"); err == nil {
		t.Fatal("expected zero retry time to fail")
	}
	if err := store.MarkOutboxFailed(context.Background(), lease, now, now.Add(time.Minute), "  "); err == nil {
		t.Fatal("expected blank failure reason to fail")
	}
	if err := store.MarkOutboxFailed(context.Background(), lease, now, now.Add(-time.Minute), "failed"); err == nil {
		t.Fatal("expected retry before failure to fail")
	}
}
