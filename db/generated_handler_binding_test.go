package db

import (
	"errors"
	"testing"

	"gorm.io/gorm"
)

func TestBindGeneratedCRUDHandlers(t *testing.T) {
	type handlers struct{ Name string }
	type deps struct {
		GeneratedCRUDHandlers handlers
	}

	var out deps
	BindGeneratedCRUDHandlers(&out, handlers{Name: "crud"})
	if out.GeneratedCRUDHandlers.Name != "crud" {
		t.Fatalf("generated CRUD handlers not bound: %#v", out)
	}
}

func TestBindGeneratedCRUDHandlersUsesAliasField(t *testing.T) {
	type handlers struct{ Name string }
	type deps struct {
		Generated handlers
	}

	var out deps
	BindGeneratedCRUDHandlers(&out, handlers{Name: "crud"})
	if out.Generated.Name != "crud" {
		t.Fatalf("generated CRUD alias not bound: %#v", out)
	}
}

func TestBindGeneratedValidatedCRUDHandlers(t *testing.T) {
	type crud struct{ Name string }
	type validated struct{ Name string }
	type deps struct {
		GeneratedCRUDHandlers      crud
		GeneratedValidatedHandlers validated
	}

	var out deps
	BindGeneratedValidatedCRUDHandlers(&out, crud{Name: "crud"}, validated{Name: "validated"})
	if out.GeneratedCRUDHandlers.Name != "crud" || out.GeneratedValidatedHandlers.Name != "validated" {
		t.Fatalf("generated validated handlers not bound: %#v", out)
	}
}

func TestBindGeneratedValidatedCRUDFieldProjections(t *testing.T) {
	type crud struct{ Name string }
	type validated struct {
		Name     string
		Workflow string
	}
	type deps struct {
		GeneratedCRUDHandlers      crud
		GeneratedValidatedHandlers validated
		Workflow                   string
	}

	var out deps
	BindGeneratedValidatedCRUDFieldProjections(
		&out,
		crud{Name: "crud"},
		validated{Name: "validated", Workflow: "workflow"},
		FieldProjection{Target: "Workflow", Source: "Workflow"},
	)
	if out.GeneratedCRUDHandlers.Name != "crud" || out.GeneratedValidatedHandlers.Name != "validated" || out.Workflow != "workflow" {
		t.Fatalf("generated validated field projections not bound: %#v", out)
	}
}

func TestBindGeneratedHookedCRUDHandlers(t *testing.T) {
	type crud struct{ Name string }
	type hooked struct{ Name string }
	type deps struct {
		GeneratedCRUDHandlers   hooked
		GeneratedHookedHandlers hooked
	}

	var out deps
	BindGeneratedHookedCRUDHandlers(&out, crud{Name: "crud"}, hooked{Name: "hooked"})
	if out.GeneratedCRUDHandlers.Name != "crud" || out.GeneratedHookedHandlers.Name != "hooked" {
		t.Fatalf("generated hooked handlers not bound: %#v", out)
	}
}

func TestBindGeneratedHookedCRUDFieldProjections(t *testing.T) {
	type crud struct{ Name string }
	type hooked struct {
		Name     string
		Workflow string
	}
	type deps struct {
		GeneratedCRUDHandlers   crud
		GeneratedHookedHandlers hooked
		Workflow                string
	}

	var out deps
	BindGeneratedHookedCRUDFieldProjections(
		&out,
		crud{Name: "crud"},
		hooked{Name: "hooked", Workflow: "workflow"},
		FieldProjection{Target: "Workflow", Source: "Workflow"},
	)
	if out.GeneratedCRUDHandlers.Name != "crud" || out.GeneratedHookedHandlers.Name != "hooked" || out.Workflow != "workflow" {
		t.Fatalf("generated hooked field projections not bound: %#v", out)
	}
}

func TestBindGeneratedCRUDHandlersPanicsWithoutField(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()

	type handlers struct{ Name string }
	type deps struct{ Other handlers }
	var out deps
	BindGeneratedCRUDHandlers(&out, handlers{Name: "crud"})
}

func TestBindReadiness(t *testing.T) {
	type deps struct {
		Readiness any
	}

	var out deps
	BindReadiness(&out, "postgres", nil)
	if out.Readiness == nil {
		t.Fatal("readiness not bound")
	}
}

func TestPrepareWithReadiness(t *testing.T) {
	type deps struct {
		Readiness any
		Name      string
	}

	out, err := PrepareWithReadiness("postgres", func(cfg string, db *gorm.DB) (deps, error) {
		_ = db
		return deps{Name: cfg}, nil
	})("ready", nil)
	if err != nil {
		t.Fatalf("prepare with readiness: %v", err)
	}
	if out.Name != "ready" || out.Readiness == nil {
		t.Fatalf("readiness wrapper not applied: %#v", out)
	}
}

func TestPrepareWithoutConfig(t *testing.T) {
	type deps struct {
		Value string
	}
	out, err := PrepareWithoutConfig[string](func(db *gorm.DB) (deps, error) {
		if db != nil {
			t.Fatalf("expected nil db in test adapter")
		}
		return deps{Value: "ok"}, nil
	})("unused", nil)
	if err != nil {
		t.Fatalf("prepare without config: %v", err)
	}
	if out.Value != "ok" {
		t.Fatalf("unexpected value: %#v", out)
	}
}

func TestPrepareWithPostgresReadiness(t *testing.T) {
	type deps struct {
		Readiness any
		Name      string
	}

	out, err := PrepareWithPostgresReadiness(func(cfg string, db *gorm.DB) (deps, error) {
		_ = db
		return deps{Name: cfg}, nil
	})("ready", nil)
	if err != nil {
		t.Fatalf("prepare with postgres readiness: %v", err)
	}
	if out.Name != "ready" || out.Readiness == nil {
		t.Fatalf("postgres readiness wrapper not applied: %#v", out)
	}
}

func TestPrepareWithoutConfigWithPostgresReadiness(t *testing.T) {
	type deps struct {
		Readiness any
		Value     string
	}

	out, err := PrepareWithoutConfigWithPostgresReadiness[string](func(db *gorm.DB) (deps, error) {
		if db != nil {
			t.Fatalf("expected nil db in test adapter")
		}
		return deps{Value: "ok"}, nil
	})("unused", nil)
	if err != nil {
		t.Fatalf("prepare without config with postgres readiness: %v", err)
	}
	if out.Value != "ok" || out.Readiness == nil {
		t.Fatalf("postgres readiness wrapper not applied: %#v", out)
	}
}

func TestPrepareWithReadinessPropagatesError(t *testing.T) {
	want := errors.New("boom")
	_, err := PrepareWithReadiness("postgres", func(cfg string, db *gorm.DB) (struct{ Readiness any }, error) {
		_ = cfg
		_ = db
		return struct{ Readiness any }{}, want
	})("ready", nil)
	if !errors.Is(err, want) {
		t.Fatalf("expected wrapped error %v, got %v", want, err)
	}
}

func TestPrepareWithReadinessValue(t *testing.T) {
	type deps struct {
		Readiness any
	}
	type hooks struct {
		Name string
	}

	out, extra, err := PrepareWithReadinessValue("postgres", func(cfg string, db *gorm.DB) (deps, hooks, error) {
		_ = cfg
		_ = db
		return deps{}, hooks{Name: "hooked"}, nil
	})("ready", nil)
	if err != nil {
		t.Fatalf("prepare with readiness value: %v", err)
	}
	if out.Readiness == nil || extra.Name != "hooked" {
		t.Fatalf("readiness value wrapper not applied: deps=%#v extra=%#v", out, extra)
	}
}

func TestPrepareWithoutConfigValue(t *testing.T) {
	type deps struct {
		Value string
	}
	type hooks struct {
		Name string
	}
	out, extra, err := PrepareWithoutConfigValue[string](func(db *gorm.DB) (deps, hooks, error) {
		if db != nil {
			t.Fatalf("expected nil db in test adapter")
		}
		return deps{Value: "ok"}, hooks{Name: "extra"}, nil
	})("unused", nil)
	if err != nil {
		t.Fatalf("prepare without config value: %v", err)
	}
	if out.Value != "ok" || extra.Name != "extra" {
		t.Fatalf("unexpected outputs: %#v %#v", out, extra)
	}
}

func TestPrepareWithPostgresReadinessValue(t *testing.T) {
	type deps struct {
		Readiness any
	}
	type hooks struct {
		Name string
	}

	out, extra, err := PrepareWithPostgresReadinessValue(func(cfg string, db *gorm.DB) (deps, hooks, error) {
		_ = cfg
		_ = db
		return deps{}, hooks{Name: "hooked"}, nil
	})("ready", nil)
	if err != nil {
		t.Fatalf("prepare with postgres readiness value: %v", err)
	}
	if out.Readiness == nil || extra.Name != "hooked" {
		t.Fatalf("postgres readiness value wrapper not applied: deps=%#v extra=%#v", out, extra)
	}
}

func TestPrepareWithoutConfigValueWithPostgresReadiness(t *testing.T) {
	type deps struct {
		Readiness any
		Value     string
	}
	type hooks struct {
		Name string
	}

	out, extra, err := PrepareWithoutConfigValueWithPostgresReadiness[string](func(db *gorm.DB) (deps, hooks, error) {
		if db != nil {
			t.Fatalf("expected nil db in test adapter")
		}
		return deps{Value: "ok"}, hooks{Name: "hooked"}, nil
	})("unused", nil)
	if err != nil {
		t.Fatalf("prepare without config value with postgres readiness: %v", err)
	}
	if out.Readiness == nil || out.Value != "ok" || extra.Name != "hooked" {
		t.Fatalf("postgres readiness value wrapper not applied: deps=%#v extra=%#v", out, extra)
	}
}

func TestPrepareWithReadinessValuePropagatesError(t *testing.T) {
	want := errors.New("boom")
	_, _, err := PrepareWithReadinessValue("postgres", func(cfg string, db *gorm.DB) (struct{ Readiness any }, struct{}, error) {
		_ = cfg
		_ = db
		return struct{ Readiness any }{}, struct{}{}, want
	})("ready", nil)
	if !errors.Is(err, want) {
		t.Fatalf("expected wrapped error %v, got %v", want, err)
	}
}

func TestProjectGeneratedFields(t *testing.T) {
	type source struct {
		AIProvider any
	}
	type deps struct {
		Provider any
	}

	var out deps
	ProjectGeneratedFields(&out, source{AIProvider: "provider"}, FieldProjection{
		Target: "Provider",
		Source: "AIProvider",
	})
	if out.Provider != "provider" {
		t.Fatalf("field projection not bound: %#v", out)
	}
}
