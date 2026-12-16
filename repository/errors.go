package repository

import (
	"context"
	"errors"
	"strings"

	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func repositoryError(op string, err error) error {
	if err == nil {
		return nil
	}
	var appErr *baseerrors.AppError
	if errors.As(err, &appErr) {
		return err
	}
	var validationErr *baseerrors.ValidationErrors
	if errors.As(err, &validationErr) {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return baseerrors.NewWithCode(baseerrors.KindNotFound, baseerrors.CodeRepositoryNotFound, "not found", err)
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return baseerrors.NewWithCode(baseerrors.KindConflict, baseerrors.CodeRepositoryConflict, "resource conflict", err)
	}
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeValidationFailed, "invalid reference", err)
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return baseerrors.NewWithCode(baseerrors.KindInternal, baseerrors.CodeRepositoryDown, "repository unavailable", err)
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505", "23P01":
			return baseerrors.NewWithCode(baseerrors.KindConflict, baseerrors.CodeRepositoryConflict, "resource conflict", err)
		case "23503":
			return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeValidationFailed, "invalid reference", err)
		case "23502":
			if column := strings.TrimSpace(pgErr.ColumnName); column != "" {
				return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeValidationFailed, "required field missing: "+column, err)
			}
			return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeValidationFailed, "required field missing", err)
		case "23514":
			return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeValidationFailed, "constraint validation failed", err)
		case "22001", "22003", "22007", "22P02":
			return baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeValidationFailed, "invalid value", err)
		case "42501":
			return baseerrors.NewWithCode(baseerrors.KindInternal, baseerrors.CodeRepositoryDenied, "repository permission denied", err)
		case "42P01", "42703", "42883":
			return baseerrors.NewWithCode(baseerrors.KindInternal, baseerrors.CodeRepositorySchema, "repository schema mismatch", err)
		case "08000", "08001", "08003", "08004", "08006", "53300", "57P01", "57P02", "57P03":
			return baseerrors.NewWithCode(baseerrors.KindInternal, baseerrors.CodeRepositoryDown, "repository unavailable", err)
		}
	}

	return baseerrors.NewWithCode(baseerrors.KindInternal, baseerrors.CodeInternalUnexpected, op+" failed", err)
}
