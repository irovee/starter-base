package db

import (
	"fmt"

	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

type specCheckedRepositoryLoader interface {
	load(*gorm.DB) error
}

type checkedValueLoader interface {
	load(*gorm.DB) error
}

type valueLoader interface {
	load(*gorm.DB)
}

type capturedCheckedValueLoader interface {
	loadCaptured() error
}

type capturedValueLoader interface {
	loadCaptured()
}

// SpecCheckedRepositorySlot stores a generated spec-backed repository port that
// can be batch-loaded through LoadSpecCheckedRepositories.
type SpecCheckedRepositorySlot[T any, ID comparable, K comparable] struct {
	spec repository.Spec[T, ID, K]
	repo repository.BaseRepositoryPort[T, ID, K]
}

// NewSpecCheckedRepositorySlot captures a RepositorySpec so the repository can
// be batch-loaded later through LoadSpecCheckedRepositories.
func NewSpecCheckedRepositorySlot[T any, ID comparable, K comparable](
	spec repository.Spec[T, ID, K],
) *SpecCheckedRepositorySlot[T, ID, K] {
	return &SpecCheckedRepositorySlot[T, ID, K]{spec: spec}
}

func (s *SpecCheckedRepositorySlot[T, ID, K]) load(db *gorm.DB) error {
	repo, err := NewSpecCheckedRepository(db, s.spec)
	if err != nil {
		return err
	}
	s.repo = repo
	return nil
}

// Value returns the loaded repository port.
func (s *SpecCheckedRepositorySlot[T, ID, K]) Value() repository.BaseRepositoryPort[T, ID, K] {
	return s.repo
}

// CheckedValueSlot stores a checked constructor result that can be batch-loaded
// through LoadCheckedValues.
type CheckedValueSlot[T any] struct {
	loadFn   func(*gorm.DB) (T, error)
	value    T
	captured bool
}

// NewCheckedValueSlot captures a checked constructor so the value can be
// batch-loaded later through LoadCheckedValues.
func NewCheckedValueSlot[T any](load func(*gorm.DB) (T, error)) *CheckedValueSlot[T] {
	return &CheckedValueSlot[T]{loadFn: load}
}

// NewCapturedCheckedValueSlot captures a checked constructor that does not
// need *gorm.DB directly so it can still join the standard LoadCheckedValues
// batch path after earlier repo/store loading has already completed.
func NewCapturedCheckedValueSlot[T any](load func() (T, error)) *CheckedValueSlot[T] {
	return &CheckedValueSlot[T]{
		loadFn: func(*gorm.DB) (T, error) {
			return load()
		},
		captured: true,
	}
}

func (s *CheckedValueSlot[T]) load(db *gorm.DB) error {
	value, err := s.loadFn(db)
	if err != nil {
		return err
	}
	s.value = value
	return nil
}

func (s *CheckedValueSlot[T]) loadCaptured() error {
	if !s.captured {
		return fmt.Errorf("checked value slot requires *gorm.DB loading")
	}
	return s.load(nil)
}

// Value returns the loaded checked constructor value.
func (s *CheckedValueSlot[T]) Value() T {
	return s.value
}

// ValueSlot stores a constructor result that can be batch-loaded through
// LoadValues.
type ValueSlot[T any] struct {
	loadFn   func(*gorm.DB) T
	value    T
	captured bool
}

// NewValueSlot captures a constructor so the value can be batch-loaded later
// through LoadValues.
func NewValueSlot[T any](load func(*gorm.DB) T) *ValueSlot[T] {
	return &ValueSlot[T]{loadFn: load}
}

// NewCapturedValueSlot captures a constructor that does not need *gorm.DB
// directly so it can still join the standard LoadValues batch path after
// earlier repo/store loading has already completed.
func NewCapturedValueSlot[T any](load func() T) *ValueSlot[T] {
	return &ValueSlot[T]{
		loadFn: func(*gorm.DB) T {
			return load()
		},
		captured: true,
	}
}

func (s *ValueSlot[T]) load(db *gorm.DB) {
	s.value = s.loadFn(db)
}

func (s *ValueSlot[T]) loadCaptured() {
	if !s.captured {
		panic("value slot requires *gorm.DB loading")
	}
	s.load(nil)
}

// Value returns the loaded constructor value.
func (s *ValueSlot[T]) Value() T {
	return s.value
}

// BindFirstArg partially applies the first argument of a two-argument builder.
//
// Architecture role:
//   - Removes repeated bootstrap closures of the form
//     `func(dep D) (V, error) { return build(arg, dep) }`.
//   - Keeps one-dependency-plus-config/app service assembly on the same
//     base-owned dependency-chain path as NewDBBackedValue helpers.
func BindFirstArg[Arg any, Dep any, Value any](
	arg Arg,
	build func(Arg, Dep) (Value, error),
) func(Dep) (Value, error) {
	return func(dep Dep) (Value, error) {
		return build(arg, dep)
	}
}

// BindSecondArg partially applies the second argument of a two-argument
// builder.
//
// Architecture role:
//   - Removes repeated bootstrap closures of the form
//     `func(dep D) (V, error) { return build(dep, arg) }`.
//   - Keeps one-dependency-plus-config/app service assembly on the same
//     base-owned dependency-chain path as NewDBBackedValue helpers.
func BindSecondArg[Dep any, Arg any, Value any](
	arg Arg,
	build func(Dep, Arg) (Value, error),
) func(Dep) (Value, error) {
	return func(dep Dep) (Value, error) {
		return build(dep, arg)
	}
}

// BindSecondArgValue partially applies the second argument of a two-argument
// builder that does not return an error.
func BindSecondArgValue[Dep any, Arg any, Value any](
	arg Arg,
	build func(Dep, Arg) Value,
) func(Dep) (Value, error) {
	return func(dep Dep) (Value, error) {
		return build(dep, arg), nil
	}
}

// BindDBFactory5 partially applies the five trailing arguments of a checked
// constructor whose first argument is *gorm.DB.
func BindDBFactory5[T any, A1 any, A2 any, A3 any, A4 any, A5 any](
	build func(*gorm.DB, A1, A2, A3, A4, A5) (T, error),
	a1 A1,
	a2 A2,
	a3 A3,
	a4 A4,
	a5 A5,
) func(*gorm.DB) (T, error) {
	return func(db *gorm.DB) (T, error) {
		return build(db, a1, a2, a3, a4, a5)
	}
}

// BindDBFactory6 partially applies the six trailing arguments of a checked
// constructor whose first argument is *gorm.DB.
func BindDBFactory6[T any, A1 any, A2 any, A3 any, A4 any, A5 any, A6 any](
	build func(*gorm.DB, A1, A2, A3, A4, A5, A6) (T, error),
	a1 A1,
	a2 A2,
	a3 A3,
	a4 A4,
	a5 A5,
	a6 A6,
) func(*gorm.DB) (T, error) {
	return func(db *gorm.DB) (T, error) {
		return build(db, a1, a2, a3, a4, a5, a6)
	}
}

// NewDBBackedValue constructs a dependency from db and immediately feeds it
// into the next constructor.
//
// Architecture role:
//   - Removes repeated bootstrap glue that does nothing beyond
//     `dep := newDep(db)` then `return build(dep)`.
//   - Keeps repo/store-to-usecase assembly in base when the module does not
//     add business logic between those two steps.
func NewDBBackedValue[Dep any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) Dep,
	build func(Dep) (Value, error),
) (Value, error) {
	return build(newDep(db))
}

// NewCheckedDBBackedValue constructs a dependency from db when the dependency
// constructor itself can fail, then immediately feeds it into the next
// constructor.
//
// Architecture role:
//   - Removes repeated bootstrap glue that does nothing beyond
//     `dep, err := newDep(db)` then `return build(dep)`.
//   - Keeps repo/store-to-usecase assembly in base when the module does not
//     add business logic between those two steps.
func NewCheckedDBBackedValue[Dep any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) (Dep, error),
	build func(Dep) (Value, error),
) (Value, error) {
	dep, err := newDep(db)
	if err != nil {
		var zero Value
		return zero, err
	}
	return build(dep)
}

// NewAdaptedDBBackedValue composes NewDBBackedValue with AdaptValueBuilder for
// the common repository/store-to-interface use case assembly path.
func NewAdaptedDBBackedValue[Dep any, Constraint any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) Dep,
	build func(Constraint) (Value, error),
) (Value, error) {
	return NewDBBackedValue(db, newDep, AdaptValueBuilder[Dep, Constraint](build))
}

// NewAdaptedDBBackedValueSlot captures the common repository/store-to-interface
// use case assembly path so multiple adapted values can be batch-loaded through
// LoadCheckedValues.
func NewAdaptedDBBackedValueSlot[Dep any, Constraint any, Value any](
	newDep func(*gorm.DB) Dep,
	build func(Constraint) (Value, error),
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewAdaptedDBBackedValue[Dep, Constraint](db, newDep, build)
	})
}

// NewAdaptedCheckedDBBackedValue composes NewCheckedDBBackedValue with
// AdaptValueBuilder for the common checked repository/store-to-interface use
// case assembly path.
func NewAdaptedCheckedDBBackedValue[Dep any, Constraint any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) (Dep, error),
	build func(Constraint) (Value, error),
) (Value, error) {
	return NewCheckedDBBackedValue(db, newDep, AdaptValueBuilder[Dep, Constraint](build))
}

// NewAdaptedCheckedDBBackedValueSlot captures the common checked
// repository/store-to-interface use case assembly path so multiple adapted
// values can be batch-loaded through LoadCheckedValues.
func NewAdaptedCheckedDBBackedValueSlot[Dep any, Constraint any, Value any](
	newDep func(*gorm.DB) (Dep, error),
	build func(Constraint) (Value, error),
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewAdaptedCheckedDBBackedValue[Dep, Constraint](db, newDep, build)
	})
}

// NewAdaptedDBBackedValueValue composes NewDBBackedValue with
// AdaptValueBuilderValue for the common repository/store-to-interface value
// builder path.
func NewAdaptedDBBackedValueValue[Dep any, Constraint any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) Dep,
	build func(Constraint) Value,
) (Value, error) {
	return NewDBBackedValue(db, newDep, AdaptValueBuilderValue[Dep, Constraint](build))
}

// NewAdaptedDBBackedValueValueSlot captures the common repository/store-to-
// interface value-builder path so multiple adapted values can be batch-loaded
// through LoadCheckedValues.
func NewAdaptedDBBackedValueValueSlot[Dep any, Constraint any, Value any](
	newDep func(*gorm.DB) Dep,
	build func(Constraint) Value,
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewAdaptedDBBackedValueValue[Dep, Constraint](db, newDep, build)
	})
}

// NewAdaptedCheckedDBBackedValueValue composes NewCheckedDBBackedValue with
// AdaptValueBuilderValue for the common checked repository/store-to-interface
// value builder path.
func NewAdaptedCheckedDBBackedValueValue[Dep any, Constraint any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) (Dep, error),
	build func(Constraint) Value,
) (Value, error) {
	return NewCheckedDBBackedValue(db, newDep, AdaptValueBuilderValue[Dep, Constraint](build))
}

// NewAdaptedCheckedDBBackedValueValueSlot captures the common checked
// repository/store-to-interface value-builder path so multiple adapted values
// can be batch-loaded through LoadCheckedValues.
func NewAdaptedCheckedDBBackedValueValueSlot[Dep any, Constraint any, Value any](
	newDep func(*gorm.DB) (Dep, error),
	build func(Constraint) Value,
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewAdaptedCheckedDBBackedValueValue[Dep, Constraint](db, newDep, build)
	})
}

// NewAdaptedBoundFirstArgCheckedDBBackedValue composes NewCheckedDBBackedValue
// with AdaptValueBuilder and BindFirstArg for the common checked repository to
// interface constructor path that also needs one stable first argument.
func NewAdaptedBoundFirstArgCheckedDBBackedValue[Arg any, Dep any, Constraint any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) (Dep, error),
	arg Arg,
	build func(Arg, Constraint) (Value, error),
) (Value, error) {
	return NewCheckedDBBackedValue(db, newDep, AdaptValueBuilder[Dep, Constraint](BindFirstArg(arg, build)))
}

// NewAdaptedBoundFirstArgCheckedDBBackedValueSlot captures the common checked
// repository-to-interface constructor path that also needs one stable first
// argument so multiple such values can be batch-loaded through LoadCheckedValues.
func NewAdaptedBoundFirstArgCheckedDBBackedValueSlot[Arg any, Dep any, Constraint any, Value any](
	newDep func(*gorm.DB) (Dep, error),
	arg Arg,
	build func(Arg, Constraint) (Value, error),
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewAdaptedBoundFirstArgCheckedDBBackedValue(db, newDep, arg, build)
	})
}

// NewLiftedDBBackedValue composes NewDBBackedValue with LiftValueBuilder for
// the common constructor path where the downstream builder returns only a
// value.
func NewLiftedDBBackedValue[Dep any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) Dep,
	build func(Dep) Value,
) (Value, error) {
	return NewDBBackedValue(db, newDep, LiftValueBuilder(build))
}

// NewLiftedDBBackedValueSlot captures the common constructor path where the
// downstream builder returns only a value, so multiple such values can be
// batch-loaded through LoadValues.
func NewLiftedDBBackedValueSlot[Dep any, Value any](
	newDep func(*gorm.DB) Dep,
	build func(Dep) Value,
) *ValueSlot[Value] {
	return NewValueSlot(func(db *gorm.DB) Value {
		value, _ := NewLiftedDBBackedValue(db, newDep, build)
		return value
	})
}

// NewLiftedCheckedDBBackedValue composes NewCheckedDBBackedValue with
// LiftValueBuilder for the common checked constructor path where the
// downstream builder returns only a value.
func NewLiftedCheckedDBBackedValue[Dep any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) (Dep, error),
	build func(Dep) Value,
) (Value, error) {
	return NewCheckedDBBackedValue(db, newDep, LiftValueBuilder(build))
}

// NewBoundSecondArgDBBackedValue composes NewDBBackedValue with BindSecondArg
// for the common one-extra-argument constructor path.
func NewBoundSecondArgDBBackedValue[Dep any, Arg any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) Dep,
	arg Arg,
	build func(Dep, Arg) (Value, error),
) (Value, error) {
	return NewDBBackedValue(db, newDep, BindSecondArg(arg, build))
}

// NewBoundSecondArgDBBackedValueSlot captures the common one-extra-argument
// constructor path so multiple such values can be batch-loaded through
// LoadCheckedValues.
func NewBoundSecondArgDBBackedValueSlot[Dep any, Arg any, Value any](
	newDep func(*gorm.DB) Dep,
	arg Arg,
	build func(Dep, Arg) (Value, error),
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewBoundSecondArgDBBackedValue(db, newDep, arg, build)
	})
}

// NewBoundSecondArgCheckedDBBackedValue composes NewCheckedDBBackedValue with
// BindSecondArg for the common checked one-extra-argument constructor path.
func NewBoundSecondArgCheckedDBBackedValue[Dep any, Arg any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) (Dep, error),
	arg Arg,
	build func(Dep, Arg) (Value, error),
) (Value, error) {
	return NewCheckedDBBackedValue(db, newDep, BindSecondArg(arg, build))
}

// NewBoundSecondArgCheckedDBBackedValueSlot captures the common checked
// one-extra-argument constructor path so multiple such values can be
// batch-loaded through LoadCheckedValues.
func NewBoundSecondArgCheckedDBBackedValueSlot[Dep any, Arg any, Value any](
	newDep func(*gorm.DB) (Dep, error),
	arg Arg,
	build func(Dep, Arg) (Value, error),
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewBoundSecondArgCheckedDBBackedValue(db, newDep, arg, build)
	})
}

// NewBoundSecondArgDBBackedValueValue composes NewDBBackedValue with
// BindSecondArgValue for the common one-extra-argument value-builder path.
func NewBoundSecondArgDBBackedValueValue[Dep any, Arg any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) Dep,
	arg Arg,
	build func(Dep, Arg) Value,
) (Value, error) {
	return NewDBBackedValue(db, newDep, BindSecondArgValue(arg, build))
}

// NewBoundSecondArgDBBackedValueValueSlot captures the common one-extra-argument
// value-builder path so multiple such values can be batch-loaded through
// LoadCheckedValues.
func NewBoundSecondArgDBBackedValueValueSlot[Dep any, Arg any, Value any](
	newDep func(*gorm.DB) Dep,
	arg Arg,
	build func(Dep, Arg) Value,
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewBoundSecondArgDBBackedValueValue(db, newDep, arg, build)
	})
}

// NewBoundSecondArgCheckedDBBackedValueValue composes NewCheckedDBBackedValue
// with BindSecondArgValue for the common checked one-extra-argument value
// builder path.
func NewBoundSecondArgCheckedDBBackedValueValue[Dep any, Arg any, Value any](
	db *gorm.DB,
	newDep func(*gorm.DB) (Dep, error),
	arg Arg,
	build func(Dep, Arg) Value,
) (Value, error) {
	return NewCheckedDBBackedValue(db, newDep, BindSecondArgValue(arg, build))
}

// NewBoundSecondArgCheckedDBBackedValueValueSlot captures the common checked
// one-extra-argument value-builder path so multiple such values can be
// batch-loaded through LoadCheckedValues.
func NewBoundSecondArgCheckedDBBackedValueValueSlot[Dep any, Arg any, Value any](
	newDep func(*gorm.DB) (Dep, error),
	arg Arg,
	build func(Dep, Arg) Value,
) *CheckedValueSlot[Value] {
	return NewCheckedValueSlot(func(db *gorm.DB) (Value, error) {
		return NewBoundSecondArgCheckedDBBackedValueValue(db, newDep, arg, build)
	})
}

// LiftValueBuilder adapts a constructor that returns only a value into the
// (Value, error) shape expected by the base DB dependency-chain helpers.
func LiftValueBuilder[Dep any, Value any](build func(Dep) Value) func(Dep) (Value, error) {
	return func(dep Dep) (Value, error) {
		return build(dep), nil
	}
}

// AdaptValueBuilder narrows a builder that accepts a wider dependency contract
// onto a more concrete dependency type.
//
// Architecture role:
//   - Removes repeated bootstrap closures of the form
//     `func(dep *Concrete) (V, error) { return build(dep) }`
//     when the real constructor already accepts the module's interface
//     contract.
//   - Keeps interface-adapter-only dependency wiring on the same base-owned
//     helper path as the other DB dependency-chain helpers.
func AdaptValueBuilder[Dep any, Constraint any, Value any](
	build func(Constraint) (Value, error),
) func(Dep) (Value, error) {
	return func(dep Dep) (Value, error) {
		return build(any(dep).(Constraint))
	}
}

// AdaptValueBuilderValue narrows a value-only builder that accepts a wider
// dependency contract onto a more concrete dependency type.
func AdaptValueBuilderValue[Dep any, Constraint any, Value any](
	build func(Constraint) Value,
) func(Dep) (Value, error) {
	return func(dep Dep) (Value, error) {
		return build(any(dep).(Constraint)), nil
	}
}

// NewSpecCheckedRepository constructs a generated spec-backed repository port
// through the base repository contract.
//
// Architecture role:
//   - Removes direct bootstrap imports of base/repository when module runtime
//     code only needs a checked repository port from generated RepositorySpec.
//   - Keeps spec-to-port framework assembly in base so modules can focus on
//     business dependency graphs instead of repository plumbing.
func NewSpecCheckedRepository[T any, ID comparable, K comparable](
	db *gorm.DB,
	spec repository.Spec[T, ID, K],
) (repository.BaseRepositoryPort[T, ID, K], error) {
	return repository.NewRepositoryPortFromSpecChecked(db, spec)
}

// LoadSpecCheckedRepositories batches generated RepositorySpec loading through
// the base repository contract.
func LoadSpecCheckedRepositories(db *gorm.DB, loaders ...specCheckedRepositoryLoader) error {
	for _, loader := range loaders {
		if loader == nil {
			continue
		}
		if err := loader.load(db); err != nil {
			return err
		}
	}
	return nil
}

// LoadCheckedValues batches checked constructor loading through the base DB
// dependency contract.
func LoadCheckedValues(db *gorm.DB, loaders ...checkedValueLoader) error {
	for _, loader := range loaders {
		if loader == nil {
			continue
		}
		if err := loader.load(db); err != nil {
			return err
		}
	}
	return nil
}

// LoadCapturedCheckedValues batches checked constructor loading for captured
// slots that do not need *gorm.DB directly after earlier repo/store loading
// has already completed.
func LoadCapturedCheckedValues(loaders ...capturedCheckedValueLoader) error {
	for _, loader := range loaders {
		if loader == nil {
			continue
		}
		if err := loader.loadCaptured(); err != nil {
			return err
		}
	}
	return nil
}

// LoadValues batches plain constructor loading through the base DB dependency
// contract.
func LoadValues(db *gorm.DB, loaders ...valueLoader) {
	for _, loader := range loaders {
		if loader == nil {
			continue
		}
		loader.load(db)
	}
}

// LoadCapturedValues batches plain constructor loading for captured slots that
// do not need *gorm.DB directly after earlier repo/store loading has already
// completed.
func LoadCapturedValues(loaders ...capturedValueLoader) {
	for _, loader := range loaders {
		if loader == nil {
			continue
		}
		loader.loadCaptured()
	}
}
