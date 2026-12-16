package httpx

import (
	"context"
	"errors"
	"testing"
)

func TestReadinessGatedBackgroundServiceRunsAfterChecksPass(t *testing.T) {
	called := false
	service := ReadinessGatedBackgroundService{
		Service: BackgroundServiceFunc{
			ServiceName: "analytics-worker",
			RunFunc: func(context.Context) error {
				called = true
				return nil
			},
		},
		Checks: map[string]HealthCheck{
			"analytics-db": func(context.Context) error { return nil },
		},
	}

	if err := service.Run(context.Background()); err != nil {
		t.Fatalf("run gated service: %v", err)
	}
	if !called {
		t.Fatal("background service was not started")
	}
}

func TestReadinessGatedBackgroundServiceDoesNotRunAfterCheckFailure(t *testing.T) {
	want := errors.New("migration missing")
	called := false
	service := ReadinessGatedBackgroundService{
		Service: BackgroundServiceFunc{
			ServiceName: "analytics-worker",
			RunFunc: func(context.Context) error {
				called = true
				return nil
			},
		},
		Checks: map[string]HealthCheck{
			"analytics-migrations": func(context.Context) error { return want },
		},
	}

	err := service.Run(context.Background())
	if !errors.Is(err, want) {
		t.Fatalf("expected migration error, got %v", err)
	}
	if called {
		t.Fatal("background service started before readiness passed")
	}
}
