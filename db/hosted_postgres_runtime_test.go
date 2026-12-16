package db

import (
	"errors"
	"io/fs"
	"net/http"
	"testing"
	"testing/fstest"

	base "github.com/irovee/starter-base"
	"github.com/irovee/starter-base/basemetadata"
	"gorm.io/gorm"
)

type hostedTestModule struct {
	name      string
	resources []basemetadata.ResourceDefinition
}

func (m hostedTestModule) Name() string                             { return m.name }
func (m hostedTestModule) Resources() []basemetadata.ResourceDefinition { return m.resources }
func (m hostedTestModule) Register(*base.App) error                 { return nil }
func (m hostedTestModule) Migrations() fs.FS {
	return fstest.MapFS{"001.sql": {Data: []byte("SELECT 1;")}}
}

func TestHostedPostgresRuntimeBindsEachModuleDatabase(t *testing.T) {
	dbs := []*gorm.DB{{}, {}}
	opened := 0
	runtime, err := newHostedPostgresRuntime(
		"platform-services",
		struct{}{},
		base.Config{}.HTTP,
		[]HostedPostgresModule{
			{Module: hostedTestModule{name: "masterdata"}, DSN: "masterdata"},
			{Module: hostedTestModule{name: "workflow"}, DSN: "workflow"},
		},
		func(dsn string, _ bool, _ string) (*gorm.DB, error) {
			if dsn == "" {
				t.Fatal("empty test DSN")
			}
			database := dbs[opened]
			opened++
			return database, nil
		},
		func(module base.Module, database *gorm.DB, dsn string) error {
			if module == nil || database == nil || dsn == "" {
				t.Fatal("schema enforcer received incomplete module binding")
			}
			return nil
		},
		func(app *base.App, databases HostedPostgresDatabases) (http.Handler, error) {
			if len(app.Modules()) != 2 {
				t.Fatalf("registered modules = %d, want 2", len(app.Modules()))
			}
			if got, _ := databases.Get("masterdata"); got != dbs[0] {
				t.Fatal("masterdata database binding mismatch")
			}
			if got, _ := databases.Get("workflow"); got != dbs[1] {
				t.Fatal("workflow database binding mismatch")
			}
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil
		},
	)
	if err != nil {
		t.Fatalf("new hosted runtime: %v", err)
	}
	if runtime.Registration == nil {
		t.Fatal("hosted runtime registration is nil")
	}
}

func TestHostedPostgresRuntimeRejectsDuplicateModuleBindingBeforeOpeningDB(t *testing.T) {
	opened := false
	module := hostedTestModule{name: "masterdata"}
	_, err := newHostedPostgresRuntime(
		"platform-services",
		struct{}{},
		base.Config{}.HTTP,
		[]HostedPostgresModule{{Module: module}, {Module: module}},
		func(string, bool, string) (*gorm.DB, error) {
			opened = true
			return &gorm.DB{}, nil
		},
		func(base.Module, *gorm.DB, string) error { return nil },
		func(*base.App, HostedPostgresDatabases) (http.Handler, error) {
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil
		},
	)
	if err == nil {
		t.Fatal("expected duplicate binding error")
	}
	if opened {
		t.Fatal("database opened before module validation completed")
	}
}

func TestHostedPostgresRuntimeEnforcesEachModuleSchemaBeforeBuild(t *testing.T) {
	dbs := []*gorm.DB{{}, {}}
	opened := 0
	var enforced []string
	built := false

	_, err := newHostedPostgresRuntime(
		"platform-services",
		struct{}{},
		base.Config{}.HTTP,
		[]HostedPostgresModule{
			{Module: hostedTestModule{name: "masterdata"}, DSN: "masterdata"},
			{Module: hostedTestModule{name: "workflow"}, DSN: "workflow"},
		},
		func(string, bool, string) (*gorm.DB, error) {
			database := dbs[opened]
			opened++
			return database, nil
		},
		func(module base.Module, database *gorm.DB, dsn string) error {
			if database != dbs[len(enforced)] {
				t.Fatalf("schema database mismatch for %s", module.Name())
			}
			enforced = append(enforced, module.Name()+":"+dsn)
			if module.Name() == "workflow" {
				return errors.New("migration 9 is required")
			}
			return nil
		},
		func(*base.App, HostedPostgresDatabases) (http.Handler, error) {
			built = true
			return http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), nil
		},
	)
	if err == nil {
		t.Fatal("expected schema validation error")
	}
	if got, want := err.Error(), "validate workflow database schema: migration 9 is required"; got != want {
		t.Fatalf("error = %q, want %q", got, want)
	}
	if got, want := len(enforced), 2; got != want {
		t.Fatalf("schema enforcement calls = %d, want %d", got, want)
	}
	if built {
		t.Fatal("handler built after schema validation failed")
	}
}

func TestHostedPostgresDatabasesRequireRejectsUnknownModule(t *testing.T) {
	databases := HostedPostgresDatabases{byModule: map[string]*gorm.DB{"analytics": {}}}
	if _, err := databases.Require("translation"); err == nil {
		t.Fatal("expected missing database binding error")
	}
}
