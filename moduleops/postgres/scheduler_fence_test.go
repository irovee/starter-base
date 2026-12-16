package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

func TestLeaseFenceRequiresTransactionAndExactOwnership(t *testing.T) {
	pg := dbtest.StartPostgres(t)
	pg.ExecSQL(t, moduleops.PostgresSchemaUp())
	store, err := NewStore(pg.DB, Config{Module: "inventory"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	configureTestJobPolicies(t, store, "inventory.import")
	if _, err := store.ClaimAndRenew(ctx, "worker-1", now, time.Hour, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	_, err = store.EnqueueOneOff(ctx, moduleops.OneOffJob{
		Module: "inventory", JobKey: "inventory.import", TenantID: uuid.Must(uuid.NewV7()).String(),
		OperationID: uuid.Must(uuid.NewV7()).String(), IdempotencyKey: "fixture", PayloadDigest: "fixture",
		Payload: []byte(`{"version":1}`), AvailableAt: now.Add(-time.Minute), MaxAttempts: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	cycle, err := store.ClaimAndRenew(ctx, "worker-1", now, time.Hour, 1, []string{"inventory.import"}, nil)
	if err != nil || len(cycle.Leases) != 1 {
		t.Fatalf("claim: %+v %v", cycle, err)
	}
	lease := cycle.Leases[0]
	if err := store.FenceLease(ctx, lease); err == nil {
		t.Fatal("accepted missing transaction")
	}
	fence := func(l moduleops.JobLease) error {
		return pg.DB.Transaction(func(tx *gorm.DB) error {
			return store.FenceLease(repository.ContextWithGORMTx(ctx, tx), l)
		})
	}
	if err := fence(lease); err != nil {
		t.Fatal(err)
	}
	for name, mutate := range map[string]func(*moduleops.JobLease){
		"tenant":  func(l *moduleops.JobLease) { l.TenantID = uuid.Must(uuid.NewV7()).String() },
		"module":  func(l *moduleops.JobLease) { l.Module = "billing" },
		"job_key": func(l *moduleops.JobLease) { l.JobKey = "inventory.other" },
		"payload": func(l *moduleops.JobLease) { l.Payload = []byte(`{"version":2}`) },
		"run":     func(l *moduleops.JobLease) { l.RunID = uuid.Must(uuid.NewV7()).String() },
		"worker":  func(l *moduleops.JobLease) { l.WorkerID = "worker-2" },
		"attempt": func(l *moduleops.JobLease) { l.Attempt++ },
	} {
		t.Run(name, func(t *testing.T) {
			changed := lease
			mutate(&changed)
			if err := fence(changed); err == nil {
				t.Fatal("accepted mismatched ownership")
			}
		})
	}
	// Even a claimant whose clock says the lease expired cannot take ownership
	// while the business transaction holds the fence. No timing/sleep dependency.
	if err := pg.DB.Transaction(func(tx *gorm.DB) error {
		if err := store.FenceLease(repository.ContextWithGORMTx(ctx, tx), lease); err != nil {
			return err
		}
		rival, err := store.ClaimAndRenew(ctx, "worker-2", now.Add(2*time.Hour), time.Hour, 1, []string{"inventory.import"}, nil)
		if err != nil {
			return err
		}
		if len(rival.Leases) != 0 {
			t.Fatal("reclaimed a fenced job")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	rival, err := store.ClaimAndRenew(ctx, "worker-2", now.Add(2*time.Hour), time.Hour, 1, []string{"inventory.import"}, nil)
	if err != nil || len(rival.Leases) != 1 {
		t.Fatalf("reclaim after commit: %+v %v", rival, err)
	}
	if err := fence(lease); err == nil {
		t.Fatal("old worker retained ownership")
	}
	if err := fence(rival.Leases[0]); err != nil {
		t.Fatal(err)
	}
	pg.ExecSQL(t, "UPDATE scheduled_jobs SET lease_until=clock_timestamp()-interval '1 second' WHERE id=?", lease.JobID)
	if err := fence(rival.Leases[0]); err == nil {
		t.Fatal("accepted expired lease")
	}
}
