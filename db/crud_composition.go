package db

import (
	"context"

	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/usecase"
	"gorm.io/gorm"
)

// NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked composes the
// repository and use-case layers at the Base bootstrap boundary.
func NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	database *gorm.DB,
	spec repository.Spec[T, string, K],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
) (usecase.SpecCheckedCRUDResource[T, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	repo, err := repository.NewRepositoryPortFromSpecChecked(database, spec)
	if err != nil {
		return usecase.SpecCheckedCRUDResource[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{}, err
	}
	service, err := usecase.NewPublicMappedStringIDAuditDomainCRUDUseCase(repo, createMapper, updateMapper, patchMapper, toResponse)
	if err != nil {
		return usecase.SpecCheckedCRUDResource[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{}, err
	}
	return usecase.SpecCheckedCRUDResource[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{Repo: repo, UseCase: service}, nil
}

// NewValidatedPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked adds
// entity validation while retaining bootstrap-owned repository construction.
func NewValidatedPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	database *gorm.DB,
	spec repository.Spec[T, string, K],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
	validate func(context.Context, *T) error,
) (usecase.SpecCheckedCRUDResource[T, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	repo, err := repository.NewRepositoryPortFromSpecChecked(database, spec)
	if err != nil {
		return usecase.SpecCheckedCRUDResource[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{}, err
	}
	service, err := usecase.NewValidatedPublicMappedStringIDAuditDomainCRUDUseCase(repo, createMapper, updateMapper, patchMapper, toResponse, validate)
	if err != nil {
		return usecase.SpecCheckedCRUDResource[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{}, err
	}
	return usecase.SpecCheckedCRUDResource[T, K, CreateRequest, UpdateRequest, PatchRequest, Response]{Repo: repo, UseCase: service}, nil
}

// NewPublicMappedStringIDAuditDomainCRUDUseCaseFromSpecChecked returns only the
// composed use-case port for bootstrap callers that do not need the repository.
func NewPublicMappedStringIDAuditDomainCRUDUseCaseFromSpecChecked[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	database *gorm.DB,
	spec repository.Spec[T, string, K],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
) (usecase.CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	resource, err := NewPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(database, spec, createMapper, updateMapper, patchMapper, toResponse)
	return resource.UseCase, err
}

// NewValidatedPublicMappedStringIDAuditDomainCRUDUseCaseFromSpecChecked returns
// the validated composed use-case port.
func NewValidatedPublicMappedStringIDAuditDomainCRUDUseCaseFromSpecChecked[T any, K comparable, CreateRequest any, UpdateRequest any, PatchRequest any, Response any](
	database *gorm.DB,
	spec repository.Spec[T, string, K],
	createMapper func(CreateRequest) *T,
	updateMapper func(*T, UpdateRequest),
	patchMapper func(*T, PatchRequest),
	toResponse func(*T) Response,
	validate func(context.Context, *T) error,
) (usecase.CRUDUseCasePort[T, string, K, CreateRequest, UpdateRequest, PatchRequest, Response], error) {
	resource, err := NewValidatedPublicMappedStringIDAuditDomainCRUDResourceFromSpecChecked(database, spec, createMapper, updateMapper, patchMapper, toResponse, validate)
	return resource.UseCase, err
}
