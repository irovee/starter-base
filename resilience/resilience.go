package resilience

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Executor wraps one attempt with a resilience mechanism such as a bulkhead.
type Executor interface {
	Execute(context.Context, func(context.Context) error) error
}

// ExecutorFunc adapts a function to Executor.
type ExecutorFunc func(context.Context, func(context.Context) error) error

func (f ExecutorFunc) Execute(ctx context.Context, operation func(context.Context) error) error {
	return f(ctx, operation)
}

// RetryPolicy bounds an in-process retry. Durable retries belong to moduleops.
type RetryPolicy struct {
	MaxAttempts    int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	Multiplier     float64
	Retryable      func(error) bool
}

// Validate rejects unbounded or ambiguous retry behavior.
func (p RetryPolicy) Validate() error {
	if p.MaxAttempts < 1 || p.MaxAttempts > 10 {
		return errors.New("max attempts must be between 1 and 10")
	}
	if p.InitialBackoff < 0 || p.MaxBackoff < 0 {
		return errors.New("retry backoff must not be negative")
	}
	if p.MaxAttempts > 1 && p.Retryable == nil {
		return errors.New("retryable classifier is required for multiple attempts")
	}
	if p.MaxAttempts > 1 && p.InitialBackoff <= 0 {
		return errors.New("initial backoff must be positive for multiple attempts")
	}
	if p.MaxBackoff > time.Minute {
		return errors.New("max backoff must not exceed one minute")
	}
	if p.MaxBackoff > 0 && p.MaxBackoff < p.InitialBackoff {
		return errors.New("max backoff must be greater than or equal to initial backoff")
	}
	if p.Multiplier != 0 && p.Multiplier < 1 {
		return errors.New("retry multiplier must be at least one")
	}
	return nil
}

// Do executes a bounded, cancellation-aware retry loop.
func Do(ctx context.Context, policy RetryPolicy, operation func(context.Context) error) error {
	if operation == nil {
		return errors.New("retry operation is required")
	}
	if err := policy.Validate(); err != nil {
		return fmt.Errorf("invalid retry policy: %w", err)
	}
	multiplier := policy.Multiplier
	if multiplier == 0 {
		multiplier = 2
	}
	backoff := policy.InitialBackoff
	var lastErr error
	for attempt := 1; attempt <= policy.MaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		lastErr = operation(ctx)
		if lastErr == nil {
			return nil
		}
		if attempt == policy.MaxAttempts || policy.Retryable == nil || !policy.Retryable(lastErr) {
			return lastErr
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return ctx.Err()
		case <-timer.C:
		}
		next := time.Duration(float64(backoff) * multiplier)
		if policy.MaxBackoff > 0 && next > policy.MaxBackoff {
			next = policy.MaxBackoff
		}
		backoff = next
	}
	return lastErr
}

// Chain composes executors from outermost to innermost.
func Chain(executors ...Executor) Executor {
	return ExecutorFunc(func(ctx context.Context, operation func(context.Context) error) error {
		wrapped := operation
		for i := len(executors) - 1; i >= 0; i-- {
			executor := executors[i]
			if executor == nil {
				continue
			}
			next := wrapped
			wrapped = func(ctx context.Context) error { return executor.Execute(ctx, next) }
		}
		return wrapped(ctx)
	})
}
