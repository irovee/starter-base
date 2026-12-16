package httpx

import (
	"context"
	"errors"
	"fmt"
	"os/signal"
)

// RunBackgroundServicesWithSignals runs worker-only processes under the same
// signal, cancellation, and failure semantics as module HTTP runtimes.
func RunBackgroundServicesWithSignals(name string, services ...BackgroundService) error {
	if name == "" || len(services) == 0 {
		return fmt.Errorf("background runtime name and services are required")
	}
	for _, service := range services {
		if service == nil || service.Name() == "" {
			return fmt.Errorf("background service name is required")
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), defaultShutdownSignals()...)
	defer stop()
	return runBackgroundServices(ctx, services...)
}

func runBackgroundServices(parent context.Context, services ...BackgroundService) error {
	if parent == nil {
		return fmt.Errorf("background runtime context is required")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	type result struct {
		name string
		err  error
	}
	results := make(chan result, len(services))
	for _, service := range services {
		service := service
		go func() { results <- result{name: service.Name(), err: service.Run(ctx)} }()
	}
	first := <-results
	parentCanceled := parent.Err() != nil
	cancel()
	for range services[1:] {
		<-results
	}
	if parentCanceled && (first.err == nil || errors.Is(first.err, context.Canceled)) {
		return nil
	}
	if first.err == nil {
		return fmt.Errorf("background service %s stopped unexpectedly", first.name)
	}
	return fmt.Errorf("background service %s: %w", first.name, first.err)
}
