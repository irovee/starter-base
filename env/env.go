package env

import (
	"os"
	"strconv"
	"strings"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
)

// String returns key or def when key is unset.
//
// Extension:
//   - Use this only for non-sensitive optional values. Required production
//     settings should use RequiredString or config.Load.
func String(key, def string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def
	}
	return value
}

// RequiredString returns key or a validation error when key is unset.
//
// Failure scenarios:
//   - Returns KindValidation when the value is empty after trimming.
func RequiredString(key string) (string, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return "", baseerrors.New(baseerrors.KindValidation, key+" is required", nil)
	}
	return value, nil
}

// Bool parses key as a boolean or returns def when key is unset.
//
// Failure scenarios:
//   - Returns KindValidation when the environment value is not a Go boolean.
func Bool(key string, def bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, baseerrors.New(baseerrors.KindValidation, "invalid bool for "+key, err)
	}
	return parsed, nil
}

// BoolOr parses key as a boolean and returns def when key is unset or invalid.
func BoolOr(key string, def bool) bool {
	return BoolValue(os.Getenv(key), def)
}

// Int64 parses key as an int64 or returns def when key is unset.
func Int64(key string, def int64) (int64, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, baseerrors.New(baseerrors.KindValidation, "invalid integer for "+key, err)
	}
	return parsed, nil
}

// IntOr parses key as an integer and returns def when key is unset or invalid.
func IntOr(key string, def int) int {
	return IntValue(os.Getenv(key), def)
}

// Duration parses key as a Go duration or returns def when key is unset.
func Duration(key string, def time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return def, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, baseerrors.New(baseerrors.KindValidation, "invalid duration for "+key, err)
	}
	return parsed, nil
}

// DurationOr parses key as a Go duration and returns def when key is unset or invalid.
func DurationOr(key string, def time.Duration) time.Duration {
	return DurationValue(os.Getenv(key), def)
}

// DurationSecondsOr parses key as a Go duration and then as integer seconds,
// returning def when key is unset or invalid.
func DurationSecondsOr(key string, def time.Duration) time.Duration {
	return DurationSecondsValue(os.Getenv(key), def)
}

// CSV parses a comma-separated environment value into trimmed non-empty values.
func CSV(key string) []string {
	return CSVValue(os.Getenv(key))
}

// CSVValue parses a comma-separated raw value into trimmed non-empty values.
func CSVValue(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	parts := strings.Split(value, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// BoolValue parses a raw boolean value and returns def when the value is empty or invalid.
func BoolValue(value string, def bool) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return def
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return def
	}
	return parsed
}

// IntValue parses a raw integer value and returns def when the value is empty or invalid.
func IntValue(value string, def int) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return def
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return def
	}
	return parsed
}

// DurationValue parses a raw Go duration value and returns def when the value is empty or invalid.
func DurationValue(value string, def time.Duration) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return def
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return def
	}
	return parsed
}

// DurationSecondsValue parses a raw Go duration value and then integer seconds,
// returning def when the value is empty or invalid.
func DurationSecondsValue(value string, def time.Duration) time.Duration {
	value = strings.TrimSpace(value)
	if value == "" {
		return def
	}
	parsed, err := time.ParseDuration(value)
	if err == nil {
		return parsed
	}
	seconds, err := strconv.Atoi(value)
	if err != nil {
		return def
	}
	return time.Duration(seconds) * time.Second
}
