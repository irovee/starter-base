package db

import (
	"fmt"
	"reflect"

	"gorm.io/gorm"
)

type FieldProjection struct {
	Target string
	Source string
}

// BindGeneratedCRUDHandlers attaches the canonical generated CRUD handler set
// onto a deps/options carrier that exposes a standard GeneratedCRUD field.
func BindGeneratedCRUDHandlers[Deps any, Handlers any](deps *Deps, handlers Handlers) {
	mustBindNamedField(deps, []string{"GeneratedCRUDHandlers", "GeneratedCRUD", "Generated"}, handlers)
}

// BindGeneratedValidatedCRUDHandlers attaches the canonical generated CRUD and
// validated handler sets onto a deps/options carrier that exposes standard
// generated handler fields.
func BindGeneratedValidatedCRUDHandlers[Deps any, CRUDHandlers any, ValidatedHandlers any](deps *Deps, crud CRUDHandlers, validated ValidatedHandlers) {
	BindGeneratedCRUDHandlers(deps, crud)
	mustBindNamedField(deps, []string{"GeneratedValidatedHandlers", "GeneratedValidated"}, validated)
}

// BindGeneratedValidatedCRUDFieldProjections attaches the canonical generated
// CRUD and validated handler sets, then projects selected validated handler
// fields onto the deps/options carrier.
func BindGeneratedValidatedCRUDFieldProjections[Deps any, CRUDHandlers any, ValidatedHandlers any](deps *Deps, crud CRUDHandlers, validated ValidatedHandlers, projections ...FieldProjection) {
	BindGeneratedValidatedCRUDHandlers(deps, crud, validated)
	ProjectGeneratedFields(deps, validated, projections...)
}

// BindGeneratedHookedCRUDHandlers attaches the canonical generated CRUD and
// hooked handler sets onto a deps/options carrier that exposes standard
// generated handler fields.
func BindGeneratedHookedCRUDHandlers[Deps any, CRUDHandlers any, HookedHandlers any](deps *Deps, crud CRUDHandlers, hooked HookedHandlers) {
	BindGeneratedCRUDHandlers(deps, crud)
	mustBindNamedField(deps, []string{"GeneratedHookedHandlers", "GeneratedHooked"}, hooked)
}

// BindGeneratedHookedCRUDFieldProjections attaches the canonical generated
// CRUD and hooked handler sets, then projects selected hooked handler fields
// onto the deps/options carrier.
func BindGeneratedHookedCRUDFieldProjections[Deps any, CRUDHandlers any, HookedHandlers any](deps *Deps, crud CRUDHandlers, hooked HookedHandlers, projections ...FieldProjection) {
	BindGeneratedHookedCRUDHandlers(deps, crud, hooked)
	ProjectGeneratedFields(deps, hooked, projections...)
}

// BindReadiness attaches the standard HTTP readiness probe onto a deps/options
// carrier that exposes a Readiness field.
func BindReadiness[Deps any](deps *Deps, name string, db *gorm.DB) {
	mustBindNamedField(deps, []string{"Readiness"}, GORMReadiness(name, db))
}

// PrepareWithoutConfig lifts a db-only prepared deps factory into the standard
// runtime callback shape when module composition does not need loaded config.
func PrepareWithoutConfig[Cfg any, Deps any](prepare func(*gorm.DB) (Deps, error)) func(Cfg, *gorm.DB) (Deps, error) {
	return func(_ Cfg, db *gorm.DB) (Deps, error) {
		return prepare(db)
	}
}

// PrepareWithReadiness wraps a prepared deps factory so the standard readiness
// probe is attached in base instead of repeated in module bootstrap.
func PrepareWithReadiness[Cfg any, Deps any](name string, prepare func(Cfg, *gorm.DB) (Deps, error)) func(Cfg, *gorm.DB) (Deps, error) {
	return func(cfg Cfg, db *gorm.DB) (Deps, error) {
		deps, err := prepare(cfg, db)
		if err != nil {
			var zero Deps
			return zero, err
		}
		BindReadiness(&deps, name, db)
		return deps, nil
	}
}

// PrepareWithPostgresReadiness wraps a prepared deps factory with the
// canonical Postgres readiness binding so module bootstrap does not repeat the
// standard readiness label.
func PrepareWithPostgresReadiness[Cfg any, Deps any](prepare func(Cfg, *gorm.DB) (Deps, error)) func(Cfg, *gorm.DB) (Deps, error) {
	return PrepareWithReadiness("postgres", prepare)
}

// PrepareWithoutConfigWithPostgresReadiness lifts a db-only prepared deps
// factory into the standard runtime callback shape and binds canonical
// Postgres readiness in one base-owned step.
func PrepareWithoutConfigWithPostgresReadiness[Cfg any, Deps any](prepare func(*gorm.DB) (Deps, error)) func(Cfg, *gorm.DB) (Deps, error) {
	return PrepareWithPostgresReadiness(PrepareWithoutConfig[Cfg](prepare))
}

// PrepareWithoutConfigValue lifts a db-only prepared deps factory plus one
// additional runtime value into the standard runtime callback shape when
// module composition does not need loaded config.
func PrepareWithoutConfigValue[Cfg any, Deps any, Extra any](prepare func(*gorm.DB) (Deps, Extra, error)) func(Cfg, *gorm.DB) (Deps, Extra, error) {
	return func(_ Cfg, db *gorm.DB) (Deps, Extra, error) {
		return prepare(db)
	}
}

// PrepareWithReadinessValue wraps a prepared deps factory with one additional
// returned runtime value, such as generated hooks, while binding readiness in
// base instead of repeating that step in module bootstrap.
func PrepareWithReadinessValue[Cfg any, Deps any, Extra any](name string, prepare func(Cfg, *gorm.DB) (Deps, Extra, error)) func(Cfg, *gorm.DB) (Deps, Extra, error) {
	return func(cfg Cfg, db *gorm.DB) (Deps, Extra, error) {
		deps, extra, err := prepare(cfg, db)
		if err != nil {
			var zeroDeps Deps
			var zeroExtra Extra
			return zeroDeps, zeroExtra, err
		}
		BindReadiness(&deps, name, db)
		return deps, extra, nil
	}
}

// PrepareWithPostgresReadinessValue wraps a prepared deps factory plus one
// additional returned runtime value with the canonical Postgres readiness
// binding.
func PrepareWithPostgresReadinessValue[Cfg any, Deps any, Extra any](prepare func(Cfg, *gorm.DB) (Deps, Extra, error)) func(Cfg, *gorm.DB) (Deps, Extra, error) {
	return PrepareWithReadinessValue("postgres", prepare)
}

// PrepareWithoutConfigValueWithPostgresReadiness lifts a db-only prepared deps
// factory plus one additional runtime value into the standard runtime callback
// shape and binds canonical Postgres readiness in one base-owned step.
func PrepareWithoutConfigValueWithPostgresReadiness[Cfg any, Deps any, Extra any](prepare func(*gorm.DB) (Deps, Extra, error)) func(Cfg, *gorm.DB) (Deps, Extra, error) {
	return PrepareWithPostgresReadinessValue(PrepareWithoutConfigValue[Cfg](prepare))
}

// ProjectGeneratedFields copies selected fields from a generated handler set
// or similar router-surface carrier onto a deps/options struct.
func ProjectGeneratedFields[Deps any, Source any](deps *Deps, source Source, projections ...FieldProjection) {
	for _, projection := range projections {
		projectNamedField(deps, source, projection.Target, projection.Source)
	}
}

func mustBindNamedField(target any, names []string, value any) {
	field := mustNamedField(target, names)
	assignValue(field, value, names[0])
}

func mustNamedField(target any, names []string) reflect.Value {
	v := reflect.ValueOf(target)
	if !v.IsValid() || v.Kind() != reflect.Pointer || v.IsNil() {
		panic(fmt.Sprintf("basedb generated handler binder requires non-nil pointer target for fields %v", names))
	}
	v = v.Elem()
	if v.Kind() != reflect.Struct {
		panic(fmt.Sprintf("basedb generated handler binder requires struct target for fields %v", names))
	}
	for _, name := range names {
		field := v.FieldByName(name)
		if field.IsValid() {
			if !field.CanSet() {
				panic(fmt.Sprintf("basedb generated handler binder cannot set field %s", name))
			}
			return field
		}
	}
	panic(fmt.Sprintf("basedb generated handler binder could not find any of fields %v", names))
}

func assignValue(field reflect.Value, value any, fieldName string) {
	incoming := reflect.ValueOf(value)
	if !incoming.IsValid() {
		field.Set(reflect.Zero(field.Type()))
		return
	}
	if incoming.Type().AssignableTo(field.Type()) {
		field.Set(incoming)
		return
	}
	if incoming.Type().ConvertibleTo(field.Type()) {
		field.Set(incoming.Convert(field.Type()))
		return
	}
	panic(fmt.Sprintf("basedb generated handler binder cannot assign %s into %s", incoming.Type(), fieldName))
}

func projectNamedField(target any, source any, targetFieldName, sourceFieldName string) {
	targetField := mustNamedField(target, []string{targetFieldName})
	sourceValue := reflect.ValueOf(source)
	if !sourceValue.IsValid() {
		panic(fmt.Sprintf("basedb generated field projection cannot read %s from invalid source", sourceFieldName))
	}
	if sourceValue.Kind() == reflect.Pointer {
		if sourceValue.IsNil() {
			panic(fmt.Sprintf("basedb generated field projection cannot read %s from nil source pointer", sourceFieldName))
		}
		sourceValue = sourceValue.Elem()
	}
	if sourceValue.Kind() != reflect.Struct {
		panic(fmt.Sprintf("basedb generated field projection requires struct source for %s", sourceFieldName))
	}
	sourceField := sourceValue.FieldByName(sourceFieldName)
	if !sourceField.IsValid() {
		panic(fmt.Sprintf("basedb generated field projection could not find source field %s", sourceFieldName))
	}
	assignValue(targetField, sourceField.Interface(), targetFieldName)
}
