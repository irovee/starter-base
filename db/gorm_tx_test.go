package db

import (
	"context"
	"testing"
	"time"

	"github.com/irovee/starter-base/observability"
)

func TestGORMTxManagerReportsMissingDB(t *testing.T) {
	var countName string
	var durationName string
	var outcome any
	manager := GORMTxManager{
		Observability: observability.Provider{
			Metrics: observability.MetricsFunc{
				CountFunc: func(_ context.Context, name string, _ int64, fields map[string]any) {
					countName = name
					outcome = fields[observability.FieldOutcome]
				},
				ObserveDurationFunc: func(_ context.Context, name string, _ time.Duration, _ map[string]any) {
					durationName = name
				},
			},
		},
	}

	if err := manager.WithinTx(context.Background(), func(context.Context) error { return nil }); err == nil {
		t.Fatal("expected missing db error")
	}
	if countName != observability.MetricDBTransactionsTotal || durationName != observability.MetricDBTransactionDuration {
		t.Fatalf("expected tx metrics, got count=%q duration=%q", countName, durationName)
	}
	if outcome != "error" {
		t.Fatalf("expected error outcome, got %#v", outcome)
	}
}

func TestGORMTxManagerRejectsNilCallback(t *testing.T) {
	manager := GORMTxManager{Policy: TxPolicy{DryRun: true}}
	if err := manager.WithinTx(context.Background(), nil); err == nil || err.Error() != "transaction function is required" {
		t.Fatalf("expected transaction function error, got %v", err)
	}
}

func TestGORMTxManagerDryRunExecutesCallbackWithoutDB(t *testing.T) {
	var countName string
	var outcome any
	called := false
	manager := GORMTxManager{
		Policy: TxPolicy{DryRun: true},
		Observability: observability.Provider{
			Metrics: observability.MetricsFunc{
				CountFunc: func(_ context.Context, name string, _ int64, fields map[string]any) {
					countName = name
					outcome = fields[observability.FieldOutcome]
				},
			},
		},
	}

	err := manager.WithinTx(context.Background(), func(ctx context.Context) error {
		called = true
		if _, ok := GORMTxFromContext(ctx); ok {
			t.Fatal("dry-run transaction must not add a gorm tx to context")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("dry-run transaction: %v", err)
	}
	if !called {
		t.Fatal("expected callback execution")
	}
	if countName != observability.MetricDBTransactionsTotal || outcome != "success" {
		t.Fatalf("expected success tx metric, got count=%q outcome=%#v", countName, outcome)
	}
}

func TestSafeTxCallbackConvertsPanicToError(t *testing.T) {
	err := safeTxCallback(func() error {
		panic("boom")
	})
	if err == nil || err.Error() != "transaction panic: boom" {
		t.Fatalf("expected panic error, got %v", err)
	}
}

func TestGORMTxManagerRejectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	manager := GORMTxManager{DB: nil}
	if err := manager.WithinTx(ctx, func(context.Context) error { return nil }); err == nil {
		t.Fatal("expected canceled context error")
	}
}
