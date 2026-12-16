package httpx

import (
	"context"
	"testing"
)

func TestBackgroundServiceFuncWaitsForCancellationWithoutFunction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	service := BackgroundServiceFunc{ServiceName: "worker"}
	if err := service.Run(ctx); err != context.Canceled {
		t.Fatalf("Run() error = %v, want context canceled", err)
	}
}

func TestRuntimeAddBackground(t *testing.T) {
	runtime := NewRuntime(struct{}{}, ServerConfig{Addr: ":8080", ReadTimeout: 1, WriteTimeout: 1, IdleTimeout: 1, ShutdownTimeout: 1, MaxBodyBytes: 1, MaxHeaderBytes: 1}, nil)
	service := BackgroundServiceFunc{ServiceName: "worker", RunFunc: func(context.Context) error { return nil }}
	runtime.AddBackground(service)
	if len(runtime.Background) != 1 || runtime.Background[0].Name() != "worker" {
		t.Fatalf("background services = %#v", runtime.Background)
	}
}
