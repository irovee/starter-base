package httpx

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestRunBackgroundServicesReportsUnexpectedCleanExit(t *testing.T) {
	err := runBackgroundServices(context.Background(), BackgroundServiceFunc{
		ServiceName: "short-lived",
		RunFunc:     func(context.Context) error { return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "short-lived stopped unexpectedly") {
		t.Fatalf("expected named unexpected-exit error, got %v", err)
	}
}

func TestRunBackgroundServicesReportsWorkerFailure(t *testing.T) {
	want := errors.New("claim failed")
	err := runBackgroundServices(context.Background(), BackgroundServiceFunc{
		ServiceName: "scheduler",
		RunFunc:     func(context.Context) error { return want },
	})
	if !errors.Is(err, want) || !strings.Contains(err.Error(), "scheduler") {
		t.Fatalf("expected named worker error, got %v", err)
	}
}

func TestRunBackgroundServicesAllowsParentCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := runBackgroundServices(ctx, BackgroundServiceFunc{
		ServiceName: "scheduler",
		RunFunc: func(ctx context.Context) error {
			<-ctx.Done()
			return ctx.Err()
		},
	})
	if err != nil {
		t.Fatalf("expected graceful cancellation, got %v", err)
	}
}
