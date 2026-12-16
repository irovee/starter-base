package env

import (
	"testing"
	"time"
)

func TestStrictEnvHelpersRejectInvalidValues(t *testing.T) {
	t.Setenv("BASE_TEST_BOOL", "not-bool")
	if _, err := Bool("BASE_TEST_BOOL", false); err == nil {
		t.Fatal("expected bool parse error")
	}

	t.Setenv("BASE_TEST_INT", "not-int")
	if _, err := Int64("BASE_TEST_INT", 0); err == nil {
		t.Fatal("expected int parse error")
	}

	t.Setenv("BASE_TEST_DURATION", "not-duration")
	if _, err := Duration("BASE_TEST_DURATION", time.Second); err == nil {
		t.Fatal("expected duration parse error")
	}
}

func TestCSVTrimsEmptyValues(t *testing.T) {
	t.Setenv("BASE_TEST_CSV", " a, ,b ,, c ")
	got := CSV("BASE_TEST_CSV")
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Fatalf("unexpected csv values: %#v", got)
	}
}

func TestCSVValueTrimsEmptyValues(t *testing.T) {
	got := CSVValue(" a, ,b ,, c ")
	if len(got) != 3 || got[0] != "a" || got[1] != "b" || got[2] != "c" {
		t.Fatalf("unexpected csv values: %#v", got)
	}
}

func TestForgivingEnvHelpersReturnDefaultsOnInvalidValues(t *testing.T) {
	t.Setenv("BASE_TEST_BOOL_OR", "not-bool")
	if got := BoolOr("BASE_TEST_BOOL_OR", true); !got {
		t.Fatalf("expected default bool, got %v", got)
	}

	t.Setenv("BASE_TEST_INT_OR", "not-int")
	if got := IntOr("BASE_TEST_INT_OR", 7); got != 7 {
		t.Fatalf("expected default int, got %d", got)
	}

	t.Setenv("BASE_TEST_DURATION_OR", "not-duration")
	if got := DurationOr("BASE_TEST_DURATION_OR", 5*time.Second); got != 5*time.Second {
		t.Fatalf("expected default duration, got %s", got)
	}

	t.Setenv("BASE_TEST_DURATION_SECONDS_OR", "not-duration")
	if got := DurationSecondsOr("BASE_TEST_DURATION_SECONDS_OR", 9*time.Second); got != 9*time.Second {
		t.Fatalf("expected default duration seconds, got %s", got)
	}
}

func TestForgivingValueHelpersPreserveExpectedFallbackShapes(t *testing.T) {
	if got := BoolValue("true", false); !got {
		t.Fatalf("expected parsed bool true, got %v", got)
	}
	if got := BoolValue("bad", true); !got {
		t.Fatalf("expected default bool true, got %v", got)
	}
	if got := IntValue("12", 3); got != 12 {
		t.Fatalf("expected parsed int 12, got %d", got)
	}
	if got := IntValue("bad", 3); got != 3 {
		t.Fatalf("expected default int 3, got %d", got)
	}
	if got := DurationValue("15m", time.Second); got != 15*time.Minute {
		t.Fatalf("expected parsed duration, got %s", got)
	}
	if got := DurationValue("bad", 4*time.Second); got != 4*time.Second {
		t.Fatalf("expected default duration, got %s", got)
	}
	if got := DurationSecondsValue("5", time.Second); got != 5*time.Second {
		t.Fatalf("expected integer seconds fallback, got %s", got)
	}
	if got := DurationSecondsValue("bad", 6*time.Second); got != 6*time.Second {
		t.Fatalf("expected default duration seconds, got %s", got)
	}
}
