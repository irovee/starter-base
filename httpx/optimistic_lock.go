package httpx

import (
	"context"
	"encoding/base64"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/repository"
)

const ifMatchHeader = "If-Match"
const etagHeader = "ETag"

func withOptimisticLockHeader(ctx context.Context, raw string) (context.Context, error) {
	token := strings.TrimSpace(raw)
	if token == "" {
		return ctx, nil
	}
	parts := strings.Split(token, ",")
	if len(parts) != 1 {
		return nil, baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeValidationFailed, "If-Match must contain exactly one value", nil)
	}
	parsed, err := decodeOptimisticLockETag(parts[0])
	if err != nil {
		return nil, baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeValidationFailed, "invalid If-Match header", err)
	}
	return repository.WithOptimisticLock(ctx, parsed), nil
}

func applyOptimisticLockETagHeader(value any, set func(string, string)) {
	if set == nil {
		return
	}
	raw, ok := optimisticLockETagValue(value)
	if !ok {
		return
	}
	set(etagHeader, encodeOptimisticLockETag(raw))
}

func optimisticLockETagValue(value any) (string, bool) {
	if value == nil {
		return "", false
	}
	if raw, ok := updatedAtString(value); ok {
		return raw, true
	}
	return "", false
}

func updatedAtString(value any) (string, bool) {
	rv := reflect.ValueOf(value)
	for rv.IsValid() && rv.Kind() == reflect.Ptr {
		if rv.IsNil() {
			return "", false
		}
		rv = rv.Elem()
	}
	if !rv.IsValid() {
		return "", false
	}
	switch rv.Kind() {
	case reflect.Struct:
		field := rv.FieldByName("UpdatedAt")
		if !field.IsValid() {
			return "", false
		}
		return stringifyOptimisticLockValue(field.Interface())
	case reflect.Map:
		iter := rv.MapRange()
		for iter.Next() {
			key := iter.Key()
			if key.Kind() == reflect.String && key.String() == "updated_at" {
				return stringifyOptimisticLockValue(iter.Value().Interface())
			}
		}
	}
	return "", false
}

func stringifyOptimisticLockValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return "", false
		}
		return typed, true
	case time.Time:
		if typed.IsZero() {
			return "", false
		}
		return typed.UTC().Format(time.RFC3339Nano), true
	case *time.Time:
		if typed == nil || typed.IsZero() {
			return "", false
		}
		return typed.UTC().Format(time.RFC3339Nano), true
	default:
		return "", false
	}
}

func encodeOptimisticLockETag(value string) string {
	return strconv.Quote(base64.RawURLEncoding.EncodeToString([]byte(value)))
}

func decodeOptimisticLockETag(value string) (any, error) {
	unquoted, err := strconv.Unquote(strings.TrimSpace(value))
	if err != nil {
		return nil, err
	}
	decoded, err := base64.RawURLEncoding.DecodeString(unquoted)
	if err != nil {
		return nil, err
	}
	raw := string(decoded)
	if raw == "" {
		return nil, fmt.Errorf("empty optimistic lock value")
	}
	if parsed, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return parsed.UTC(), nil
	}
	if parsed, err := time.Parse(time.RFC3339, raw); err == nil {
		return parsed.UTC(), nil
	}
	return raw, nil
}
