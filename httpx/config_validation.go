package httpx

import (
	"fmt"
	"reflect"

	"github.com/irovee/starter-base/basemetadata"
	"github.com/irovee/starter-base/query"
	baseusecase "github.com/irovee/starter-base/usecase"
)

func validateResourceConfig[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg ResourceConfig[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) error {
	if isNilCRUDService[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response](cfg.Service) {
		return fmt.Errorf("resource service is required")
	}
	if cfg.PatchFieldResolver == nil && cfg.RootFilterResolver == nil {
		return fmt.Errorf("resource patch field resolver is required")
	}
	if err := validateQueryLimits(cfg.QueryLimits); err != nil {
		return err
	}
	return nil
}

func validateResourceFactoryConfig[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	cfg ResourceFactoryConfig[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) error {
	if isNilCRUDService[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response](cfg.Service) {
		return fmt.Errorf("resource service is required")
	}
	if err := validateResourceDefinition(cfg.ResourceDefinition); err != nil {
		return err
	}
	if err := validateQueryLimits(cfg.QueryLimits); err != nil {
		return err
	}
	return nil
}

func validateDomainHTTPConfig[K ~string, Response any](cfg DomainHTTPConfig[K, Response]) error {
	if err := validateResourceDefinition(cfg.ResourceDefinition); err != nil {
		return err
	}
	if cfg.ListResponse == nil {
		return fmt.Errorf("domain http list response is required")
	}
	if cfg.PaginationMode == query.PaginationAuto || cfg.PaginationMode == query.PaginationCursor {
		if cfg.CursorColumn == "" {
			return fmt.Errorf("domain http cursor column is required")
		}
	}
	if err := validateQueryLimits(cfg.QueryLimits); err != nil {
		return err
	}
	return nil
}

func validateResourceDefinition(def basemetadata.ResourceDefinition) error {
	return basemetadata.ValidateResourceDefinition(def)
}

func validateQueryLimits(limits query.Limits) error {
	if limits.MaxLimit < 0 {
		return fmt.Errorf("query max limit cannot be negative")
	}
	if limits.MaxOffset < 0 {
		return fmt.Errorf("query max offset cannot be negative")
	}
	if limits.MaxIncludeDepth < 0 {
		return fmt.Errorf("query max include depth cannot be negative")
	}
	if limits.MaxIncludeCount < 0 {
		return fmt.Errorf("query max include count cannot be negative")
	}
	if limits.MaxSelectFields < 0 {
		return fmt.Errorf("query max select fields cannot be negative")
	}
	if limits.MaxSortFields < 0 {
		return fmt.Errorf("query max sort fields cannot be negative")
	}
	if limits.MaxFilterConditions < 0 {
		return fmt.Errorf("query max filter conditions cannot be negative")
	}
	if limits.MaxFilterDepth < 0 {
		return fmt.Errorf("query max filter depth cannot be negative")
	}
	if limits.MaxInValues < 0 {
		return fmt.Errorf("query max in values cannot be negative")
	}
	if limits.MaxCost < 0 {
		return fmt.Errorf("query max cost cannot be negative")
	}
	normalized := query.NormalizeLimits(limits)
	if normalized.MaxLimit <= 0 {
		return fmt.Errorf("query max limit must be positive")
	}
	if normalized.MaxOffset < 0 {
		return fmt.Errorf("query max offset cannot be negative")
	}
	if normalized.MaxIncludeDepth <= 0 {
		return fmt.Errorf("query max include depth must be positive")
	}
	if normalized.MaxIncludeCount <= 0 {
		return fmt.Errorf("query max include count must be positive")
	}
	if normalized.MaxSelectFields <= 0 {
		return fmt.Errorf("query max select fields must be positive")
	}
	if normalized.MaxSortFields <= 0 {
		return fmt.Errorf("query max sort fields must be positive")
	}
	if normalized.MaxFilterConditions <= 0 {
		return fmt.Errorf("query max filter conditions must be positive")
	}
	if normalized.MaxFilterDepth <= 0 {
		return fmt.Errorf("query max filter depth must be positive")
	}
	if normalized.MaxInValues <= 0 {
		return fmt.Errorf("query max in values must be positive")
	}
	if normalized.MaxCost <= 0 {
		return fmt.Errorf("query max cost must be positive")
	}
	return nil
}

func isNilCRUDService[T any, ID ~string, K ~string, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	service baseusecase.CRUDUseCasePort[T, ID, K, CreateRequest, UpdateRequest, PatchRequest, Response],
) bool {
	if service == nil {
		return true
	}
	value := reflect.ValueOf(service)
	switch value.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return value.IsNil()
	default:
		return false
	}
}
