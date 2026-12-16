package repository

import (
	"fmt"
	"strings"

	"gorm.io/gorm"
)

// RegisteredSpec is a type-erased repository spec entry suitable for
// production readiness checks across many generated resource types.
//
// Architecture role:
//   - Allows production readiness validation to inspect heterogeneous generic
//     repository specs through one stable registry shape.
type RegisteredSpec struct {
	Name     string
	validate func(*gorm.DB) error
}

// NewRegisteredSpec wraps a typed repository Spec in a non-generic validation
// entry.
//
// Extension:
//   - Generated modules can expose slices of RegisteredSpec without leaking
//     their generic model types into root bootstrap code.
func NewRegisteredSpec[T any, ID comparable, K comparable](name string, spec Spec[T, ID, K]) RegisteredSpec {
	return RegisteredSpec{
		Name: strings.TrimSpace(name),
		validate: func(db *gorm.DB) error {
			return ValidateSpec(db, spec)
		},
	}
}

// Validate verifies the registered spec against db.
func (s RegisteredSpec) Validate(db *gorm.DB) error {
	if strings.TrimSpace(s.Name) == "" {
		return fmt.Errorf("repository spec name is required")
	}
	if s.validate == nil {
		return fmt.Errorf("repository spec %s validator is required", s.Name)
	}
	return s.validate(db)
}

// ValidateRegisteredSpecs validates every registered repository spec.
//
// Failure scenarios:
//   - Missing DB when specs are present.
//   - Missing spec name or validator.
//   - Any typed repository spec contract failure.
func ValidateRegisteredSpecs(db *gorm.DB, specs []RegisteredSpec) error {
	if len(specs) == 0 {
		return nil
	}
	if db == nil {
		return fmt.Errorf("repository spec db is required")
	}
	var messages []string
	for _, spec := range specs {
		if err := spec.Validate(db); err != nil {
			name := strings.TrimSpace(spec.Name)
			if name == "" {
				name = "repository spec"
			}
			messages = append(messages, name+": "+err.Error())
		}
	}
	if len(messages) > 0 {
		return fmt.Errorf("repository spec validation failed: %s", strings.Join(messages, "; "))
	}
	return nil
}
