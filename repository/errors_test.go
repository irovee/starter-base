package repository

import (
	"context"
	"errors"
	"testing"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func TestRepositoryErrorMapsGORMErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		kind baseerrors.Kind
		code string
	}{
		{
			name: "not found",
			err:  gorm.ErrRecordNotFound,
			kind: baseerrors.KindNotFound,
			code: baseerrors.CodeRepositoryNotFound,
		},
		{
			name: "duplicate",
			err:  gorm.ErrDuplicatedKey,
			kind: baseerrors.KindConflict,
			code: baseerrors.CodeRepositoryConflict,
		},
		{
			name: "foreign key",
			err:  gorm.ErrForeignKeyViolated,
			kind: baseerrors.KindValidation,
			code: baseerrors.CodeValidationFailed,
		},
		{
			name: "deadline",
			err:  context.DeadlineExceeded,
			kind: baseerrors.KindInternal,
			code: baseerrors.CodeRepositoryDown,
		},
		{
			name: "canceled",
			err:  context.Canceled,
			kind: baseerrors.KindInternal,
			code: baseerrors.CodeRepositoryDown,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := repositoryError("create", tt.err)
			assertAppError(t, got, tt.kind, tt.code)
		})
	}
}

func TestRepositoryErrorMapsPostgresSQLStates(t *testing.T) {
	tests := []struct {
		name    string
		code    string
		kind    baseerrors.Kind
		errCode string
	}{
		{name: "unique", code: "23505", kind: baseerrors.KindConflict, errCode: baseerrors.CodeRepositoryConflict},
		{name: "exclusion", code: "23P01", kind: baseerrors.KindConflict, errCode: baseerrors.CodeRepositoryConflict},
		{name: "foreign key", code: "23503", kind: baseerrors.KindValidation, errCode: baseerrors.CodeValidationFailed},
		{name: "not null", code: "23502", kind: baseerrors.KindValidation, errCode: baseerrors.CodeValidationFailed},
		{name: "check", code: "23514", kind: baseerrors.KindValidation, errCode: baseerrors.CodeValidationFailed},
		{name: "invalid text", code: "22P02", kind: baseerrors.KindValidation, errCode: baseerrors.CodeValidationFailed},
		{name: "permission denied", code: "42501", kind: baseerrors.KindInternal, errCode: baseerrors.CodeRepositoryDenied},
		{name: "undefined table", code: "42P01", kind: baseerrors.KindInternal, errCode: baseerrors.CodeRepositorySchema},
		{name: "undefined column", code: "42703", kind: baseerrors.KindInternal, errCode: baseerrors.CodeRepositorySchema},
		{name: "connection failure", code: "08006", kind: baseerrors.KindInternal, errCode: baseerrors.CodeRepositoryDown},
		{name: "too many connections", code: "53300", kind: baseerrors.KindInternal, errCode: baseerrors.CodeRepositoryDown},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := repositoryError("create", &pgconn.PgError{Code: tt.code})
			assertAppError(t, got, tt.kind, tt.errCode)
		})
	}
}

func TestRepositoryErrorIncludesPostgresNotNullColumn(t *testing.T) {
	got := repositoryError("create", &pgconn.PgError{Code: "23502", ColumnName: "owner_user_id"})
	appErr := assertAppError(t, got, baseerrors.KindValidation, baseerrors.CodeValidationFailed)
	if appErr.Message != "required field missing: owner_user_id" {
		t.Fatalf("message = %q", appErr.Message)
	}
}

func TestRepositoryErrorMapsUnknownErrorToInternal(t *testing.T) {
	got := repositoryError("create", errors.New("driver failed"))
	appErr := assertAppError(t, got, baseerrors.KindInternal, baseerrors.CodeInternalUnexpected)
	if appErr.Message != "create failed" {
		t.Fatalf("expected safe operation message, got %q", appErr.Message)
	}
}

func TestRepositoryErrorPreservesClassifiedErrors(t *testing.T) {
	original := baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeQueryInvalid, "invalid query", errors.New("bad field"))
	got := repositoryError("transaction", original)
	if got != original {
		t.Fatalf("expected classified error to be preserved")
	}
}

func assertAppError(t *testing.T, err error, kind baseerrors.Kind, code string) *baseerrors.AppError {
	t.Helper()
	var appErr *baseerrors.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("expected app error, got %T: %v", err, err)
	}
	if appErr.Kind != kind {
		t.Fatalf("expected kind %s, got %s", kind, appErr.Kind)
	}
	if appErr.Code != code {
		t.Fatalf("expected code %s, got %s", code, appErr.Code)
	}
	if appErr.Cause == nil {
		t.Fatal("expected original cause to be preserved")
	}
	return appErr
}
