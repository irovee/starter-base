package resilience

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestDoRetriesOnlyClassifiedErrors(t *testing.T) {
	retryable := errors.New("retryable")
	attempts := 0
	err := Do(context.Background(), RetryPolicy{
		MaxAttempts: 3, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond,
		Retryable: func(err error) bool { return errors.Is(err, retryable) },
	}, func(context.Context) error {
		attempts++
		if attempts < 3 {
			return retryable
		}
		return nil
	})
	if err != nil || attempts != 3 {
		t.Fatalf("Do() err = %v, attempts = %d", err, attempts)
	}

	nonRetryable := errors.New("stop")
	attempts = 0
	err = Do(context.Background(), RetryPolicy{
		MaxAttempts: 3, InitialBackoff: time.Millisecond, Retryable: func(error) bool { return false },
	}, func(context.Context) error { attempts++; return nonRetryable })
	if !errors.Is(err, nonRetryable) || attempts != 1 {
		t.Fatalf("non-retryable operation err = %v, attempts = %d", err, attempts)
	}
}

func TestDoHonorsCancellationDuringBackoff(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	err := Do(ctx, RetryPolicy{
		MaxAttempts: 2, InitialBackoff: time.Hour, Retryable: func(error) bool { return true },
	}, func(context.Context) error {
		cancel()
		return errors.New("retry")
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Do() err = %v, want context canceled", err)
	}
}

func TestChainPreservesExecutorOrder(t *testing.T) {
	var calls []string
	executor := func(name string) ExecutorFunc {
		return func(ctx context.Context, next func(context.Context) error) error {
			calls = append(calls, name+":before")
			err := next(ctx)
			calls = append(calls, name+":after")
			return err
		}
	}
	err := Chain(executor("outer"), executor("inner")).Execute(context.Background(), func(context.Context) error {
		calls = append(calls, "operation")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"outer:before", "inner:before", "operation", "inner:after", "outer:after"}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %#v, want %#v", calls, want)
	}
}
