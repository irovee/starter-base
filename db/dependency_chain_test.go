package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"sync"
	"testing"

	"github.com/irovee/starter-base/query"
	"github.com/irovee/starter-base/repository"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestBindFirstArg(t *testing.T) {
	build := BindFirstArg("cfg", func(arg string, dep int) (string, error) {
		return arg + ":" + string(rune('0'+dep)), nil
	})
	got, err := build(7)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "cfg:7" {
		t.Fatalf("got = %q, want %q", got, "cfg:7")
	}
}

func TestBindSecondArg(t *testing.T) {
	build := BindSecondArg("cfg", func(dep int, arg string) (string, error) {
		return arg + ":" + string(rune('0'+dep)), nil
	})
	got, err := build(3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "cfg:3" {
		t.Fatalf("got = %q, want %q", got, "cfg:3")
	}
}

func TestBindSecondArgValue(t *testing.T) {
	build := BindSecondArgValue("cfg", func(dep int, arg string) string {
		return arg + ":" + string(rune('0'+dep))
	})
	got, err := build(5)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "cfg:5" {
		t.Fatalf("got = %q, want %q", got, "cfg:5")
	}
}

func TestBindDBFactory5(t *testing.T) {
	build := BindDBFactory5(func(_ *gorm.DB, a1, a2, a3, a4, a5 string) (string, error) {
		return a1 + a2 + a3 + a4 + a5, nil
	}, "a", "b", "c", "d", "e")
	got, err := build(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "abcde" {
		t.Fatalf("got = %q, want %q", got, "abcde")
	}
}

func TestBindDBFactory6(t *testing.T) {
	build := BindDBFactory6(func(_ *gorm.DB, a1, a2, a3, a4, a5, a6 string) (string, error) {
		return a1 + a2 + a3 + a4 + a5 + a6, nil
	}, "a", "b", "c", "d", "e", "f")
	got, err := build(nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "abcdef" {
		t.Fatalf("got = %q, want %q", got, "abcdef")
	}
}

func TestNewDBBackedValueBuildsFromDependency(t *testing.T) {
	type dep struct{ name string }
	type value struct{ depName string }

	got, err := NewDBBackedValue((*gorm.DB)(nil), func(*gorm.DB) dep {
		return dep{name: "repo"}
	}, func(d dep) (value, error) {
		return value{depName: d.name}, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.depName != "repo" {
		t.Fatalf("dep name = %q, want %q", got.depName, "repo")
	}
}

func TestNewCheckedDBBackedValueReturnsDependencyError(t *testing.T) {
	want := errors.New("boom")

	_, err := NewCheckedDBBackedValue((*gorm.DB)(nil), func(*gorm.DB) (string, error) {
		return "", want
	}, func(string) (int, error) {
		return 0, nil
	})
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func TestNewCheckedDBBackedValueBuildsAfterDependency(t *testing.T) {
	got, err := NewCheckedDBBackedValue((*gorm.DB)(nil), func(*gorm.DB) (string, error) {
		return "store", nil
	}, func(dep string) (int, error) {
		if dep != "store" {
			t.Fatalf("dep = %q, want %q", dep, "store")
		}
		return 7, nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 7 {
		t.Fatalf("got = %d, want 7", got)
	}
}

func TestNewAdaptedDBBackedValue(t *testing.T) {
	got, err := NewAdaptedDBBackedValue[adaptValueBuilderDep, adaptValueBuilderContract]((*gorm.DB)(nil), func(*gorm.DB) adaptValueBuilderDep {
		return adaptValueBuilderDep{}
	}, func(dep adaptValueBuilderContract) (string, error) {
		return dep.Value(), nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewAdaptedDBBackedValueSlot(t *testing.T) {
	slot := NewAdaptedDBBackedValueSlot[adaptValueBuilderDep, adaptValueBuilderContract](func(*gorm.DB) adaptValueBuilderDep {
		return adaptValueBuilderDep{}
	}, func(dep adaptValueBuilderContract) (string, error) {
		return dep.Value(), nil
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewAdaptedCheckedDBBackedValue(t *testing.T) {
	got, err := NewAdaptedCheckedDBBackedValue[adaptValueBuilderDep, adaptValueBuilderContract]((*gorm.DB)(nil), func(*gorm.DB) (adaptValueBuilderDep, error) {
		return adaptValueBuilderDep{}, nil
	}, func(dep adaptValueBuilderContract) (string, error) {
		return dep.Value(), nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewAdaptedCheckedDBBackedValueSlot(t *testing.T) {
	slot := NewAdaptedCheckedDBBackedValueSlot[adaptValueBuilderDep, adaptValueBuilderContract](func(*gorm.DB) (adaptValueBuilderDep, error) {
		return adaptValueBuilderDep{}, nil
	}, func(dep adaptValueBuilderContract) (string, error) {
		return dep.Value(), nil
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewAdaptedDBBackedValueValue(t *testing.T) {
	got, err := NewAdaptedDBBackedValueValue[adaptValueBuilderDep, adaptValueBuilderContract]((*gorm.DB)(nil), func(*gorm.DB) adaptValueBuilderDep {
		return adaptValueBuilderDep{}
	}, func(dep adaptValueBuilderContract) string {
		return dep.Value()
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewAdaptedDBBackedValueValueSlot(t *testing.T) {
	slot := NewAdaptedDBBackedValueValueSlot[adaptValueBuilderDep, adaptValueBuilderContract](func(*gorm.DB) adaptValueBuilderDep {
		return adaptValueBuilderDep{}
	}, func(dep adaptValueBuilderContract) string {
		return dep.Value()
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewAdaptedCheckedDBBackedValueValue(t *testing.T) {
	got, err := NewAdaptedCheckedDBBackedValueValue[adaptValueBuilderDep, adaptValueBuilderContract]((*gorm.DB)(nil), func(*gorm.DB) (adaptValueBuilderDep, error) {
		return adaptValueBuilderDep{}, nil
	}, func(dep adaptValueBuilderContract) string {
		return dep.Value()
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewAdaptedCheckedDBBackedValueValueSlot(t *testing.T) {
	slot := NewAdaptedCheckedDBBackedValueValueSlot[adaptValueBuilderDep, adaptValueBuilderContract](func(*gorm.DB) (adaptValueBuilderDep, error) {
		return adaptValueBuilderDep{}, nil
	}, func(dep adaptValueBuilderContract) string {
		return dep.Value()
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewAdaptedBoundFirstArgCheckedDBBackedValue(t *testing.T) {
	got, err := NewAdaptedBoundFirstArgCheckedDBBackedValue[string, adaptValueBuilderDep, adaptValueBuilderContract]((*gorm.DB)(nil), func(*gorm.DB) (adaptValueBuilderDep, error) {
		return adaptValueBuilderDep{}, nil
	}, "cfg", func(arg string, dep adaptValueBuilderContract) (string, error) {
		return arg + ":" + dep.Value(), nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "cfg:ok" {
		t.Fatalf("got = %q, want %q", got, "cfg:ok")
	}
}

func TestNewAdaptedBoundFirstArgCheckedDBBackedValueSlot(t *testing.T) {
	slot := NewAdaptedBoundFirstArgCheckedDBBackedValueSlot[string, adaptValueBuilderDep, adaptValueBuilderContract](
		func(*gorm.DB) (adaptValueBuilderDep, error) { return adaptValueBuilderDep{}, nil },
		"cfg",
		func(arg string, dep adaptValueBuilderContract) (string, error) {
			return arg + ":" + dep.Value(), nil
		},
	)
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != "cfg:ok" {
		t.Fatalf("got = %q, want %q", got, "cfg:ok")
	}
}

func TestNewLiftedDBBackedValue(t *testing.T) {
	got, err := NewLiftedDBBackedValue((*gorm.DB)(nil), func(*gorm.DB) string {
		return "store"
	}, func(dep string) int {
		return len(dep)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 5 {
		t.Fatalf("got = %d, want 5", got)
	}
}

func TestNewLiftedDBBackedValueSlot(t *testing.T) {
	slot := NewLiftedDBBackedValueSlot(func(*gorm.DB) string {
		return "store"
	}, func(dep string) int {
		return len(dep)
	})
	LoadValues((*gorm.DB)(nil), slot)
	if got := slot.Value(); got != 5 {
		t.Fatalf("got = %d, want 5", got)
	}
}

func TestNewLiftedCheckedDBBackedValue(t *testing.T) {
	got, err := NewLiftedCheckedDBBackedValue((*gorm.DB)(nil), func(*gorm.DB) (string, error) {
		return "store", nil
	}, func(dep string) int {
		return len(dep)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 5 {
		t.Fatalf("got = %d, want 5", got)
	}
}

func TestNewBoundSecondArgDBBackedValue(t *testing.T) {
	got, err := NewBoundSecondArgDBBackedValue((*gorm.DB)(nil), func(*gorm.DB) string {
		return "store"
	}, "cfg", func(dep, arg string) (int, error) {
		return len(dep) + len(arg), nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 8 {
		t.Fatalf("got = %d, want 8", got)
	}
}

func TestNewBoundSecondArgDBBackedValueSlot(t *testing.T) {
	slot := NewBoundSecondArgDBBackedValueSlot(func(*gorm.DB) string {
		return "store"
	}, "cfg", func(dep, arg string) (int, error) {
		return len(dep) + len(arg), nil
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != 8 {
		t.Fatalf("got = %d, want 8", got)
	}
}

func TestNewBoundSecondArgCheckedDBBackedValue(t *testing.T) {
	got, err := NewBoundSecondArgCheckedDBBackedValue((*gorm.DB)(nil), func(*gorm.DB) (string, error) {
		return "store", nil
	}, "cfg", func(dep, arg string) (int, error) {
		return len(dep) + len(arg), nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 8 {
		t.Fatalf("got = %d, want 8", got)
	}
}

func TestNewBoundSecondArgCheckedDBBackedValueSlot(t *testing.T) {
	slot := NewBoundSecondArgCheckedDBBackedValueSlot(func(*gorm.DB) (string, error) {
		return "store", nil
	}, "cfg", func(dep, arg string) (int, error) {
		return len(dep) + len(arg), nil
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != 8 {
		t.Fatalf("got = %d, want 8", got)
	}
}

func TestNewBoundSecondArgDBBackedValueValue(t *testing.T) {
	got, err := NewBoundSecondArgDBBackedValueValue((*gorm.DB)(nil), func(*gorm.DB) string {
		return "store"
	}, "cfg", func(dep, arg string) int {
		return len(dep) + len(arg)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 8 {
		t.Fatalf("got = %d, want 8", got)
	}
}

func TestNewBoundSecondArgDBBackedValueValueSlot(t *testing.T) {
	slot := NewBoundSecondArgDBBackedValueValueSlot(func(*gorm.DB) string {
		return "store"
	}, "cfg", func(dep, arg string) int {
		return len(dep) + len(arg)
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != 8 {
		t.Fatalf("got = %d, want 8", got)
	}
}

func TestNewBoundSecondArgCheckedDBBackedValueValue(t *testing.T) {
	got, err := NewBoundSecondArgCheckedDBBackedValueValue((*gorm.DB)(nil), func(*gorm.DB) (string, error) {
		return "store", nil
	}, "cfg", func(dep, arg string) int {
		return len(dep) + len(arg)
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 8 {
		t.Fatalf("got = %d, want 8", got)
	}
}

func TestNewBoundSecondArgCheckedDBBackedValueValueSlot(t *testing.T) {
	slot := NewBoundSecondArgCheckedDBBackedValueValueSlot(func(*gorm.DB) (string, error) {
		return "store", nil
	}, "cfg", func(dep, arg string) int {
		return len(dep) + len(arg)
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != 8 {
		t.Fatalf("got = %d, want 8", got)
	}
}

func TestLiftValueBuilder(t *testing.T) {
	build := LiftValueBuilder(func(dep string) int {
		return len(dep)
	})
	got, err := build("store")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 5 {
		t.Fatalf("got = %d, want 5", got)
	}
}

func TestAdaptValueBuilder(t *testing.T) {
	build := AdaptValueBuilder[adaptValueBuilderContract](func(dep adaptValueBuilderContract) (string, error) {
		return dep.Value(), nil
	})
	got, err := build(adaptValueBuilderDep{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestAdaptValueBuilderValue(t *testing.T) {
	build := AdaptValueBuilderValue[adaptValueBuilderContract](func(dep adaptValueBuilderContract) string {
		return dep.Value()
	})
	got, err := build(adaptValueBuilderDep{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestNewSpecCheckedRepositoryReturnsConfiguredPort(t *testing.T) {
	type widget struct {
		ID string `gorm:"column:id;primaryKey"`
	}

	port, err := NewSpecCheckedRepository(openSpecCheckedRepositoryDryRunDB(t), repository.Spec[widget, string, string]{
		Model:    &widget{},
		Table:    "widgets",
		IDColumn: "id",
		Fields: query.FieldResolverFunc[string](func(field string) string {
			return field
		}),
		DefaultSort: []query.Sort[string]{{Field: "id"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if port == nil {
		t.Fatal("expected non-nil repository port")
	}
}

func TestLoadSpecCheckedRepositoriesPopulatesSlots(t *testing.T) {
	type widget struct {
		ID string `gorm:"column:id;primaryKey"`
	}

	slot := NewSpecCheckedRepositorySlot(repository.Spec[widget, string, string]{
		Model:    &widget{},
		Table:    "widgets",
		IDColumn: "id",
		Fields: query.FieldResolverFunc[string](func(field string) string {
			return field
		}),
		DefaultSort: []query.Sort[string]{{Field: "id"}},
	})
	if err := LoadSpecCheckedRepositories(openSpecCheckedRepositoryDryRunDB(t), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if slot.Value() == nil {
		t.Fatal("expected loaded repository port")
	}
}

func TestLoadCheckedValuesPopulatesSlots(t *testing.T) {
	first := NewCheckedValueSlot(func(*gorm.DB) (string, error) {
		return "a", nil
	})
	second := NewCheckedValueSlot(func(*gorm.DB) (int, error) {
		return 7, nil
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), first, second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.Value() != "a" || second.Value() != 7 {
		t.Fatalf("unexpected loaded values: %q %d", first.Value(), second.Value())
	}
}

func TestNewCapturedCheckedValueSlot(t *testing.T) {
	slot := NewCapturedCheckedValueSlot(func() (string, error) {
		return "ok", nil
	})
	if err := LoadCheckedValues((*gorm.DB)(nil), slot); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := slot.Value(); got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestLoadCapturedCheckedValuesPopulatesSlots(t *testing.T) {
	first := NewCapturedCheckedValueSlot(func() (string, error) {
		return "a", nil
	})
	second := NewCapturedCheckedValueSlot(func() (int, error) {
		return 7, nil
	})
	if err := LoadCapturedCheckedValues(first, second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if first.Value() != "a" || second.Value() != 7 {
		t.Fatalf("unexpected loaded values: %q %d", first.Value(), second.Value())
	}
}

func TestLoadValuesPopulatesSlots(t *testing.T) {
	foo := NewValueSlot(func(*gorm.DB) string { return "foo" })
	bar := NewValueSlot(func(*gorm.DB) int { return 7 })

	LoadValues((*gorm.DB)(nil), foo, bar)

	if got := foo.Value(); got != "foo" {
		t.Fatalf("foo = %q, want %q", got, "foo")
	}
	if got := bar.Value(); got != 7 {
		t.Fatalf("bar = %d, want 7", got)
	}
}

func TestNewCapturedValueSlot(t *testing.T) {
	slot := NewCapturedValueSlot(func() string { return "ok" })
	LoadValues((*gorm.DB)(nil), slot)
	if got := slot.Value(); got != "ok" {
		t.Fatalf("got = %q, want %q", got, "ok")
	}
}

func TestLoadCapturedValuesPopulatesSlots(t *testing.T) {
	foo := NewCapturedValueSlot(func() string { return "foo" })
	bar := NewCapturedValueSlot(func() int { return 7 })

	LoadCapturedValues(foo, bar)

	if got := foo.Value(); got != "foo" {
		t.Fatalf("foo = %q, want %q", got, "foo")
	}
	if got := bar.Value(); got != 7 {
		t.Fatalf("bar = %d, want 7", got)
	}
}

func TestLoadCheckedValuesPropagatesError(t *testing.T) {
	want := errors.New("boom")
	first := NewCheckedValueSlot(func(*gorm.DB) (string, error) {
		return "", want
	})
	second := NewCheckedValueSlot(func(*gorm.DB) (int, error) {
		return 7, nil
	})
	err := LoadCheckedValues((*gorm.DB)(nil), first, second)
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
}

func TestLoadCapturedCheckedValuesRejectsDBBackedSlots(t *testing.T) {
	slot := NewCheckedValueSlot(func(*gorm.DB) (string, error) {
		return "a", nil
	})
	if err := LoadCapturedCheckedValues(slot); err == nil {
		t.Fatal("expected captured checked loader to reject db-backed slot")
	}
}

func openSpecCheckedRepositoryDryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	specCheckedRepositoryDriverOnce.Do(func() {
		sql.Register("db_spec_checked_test", specCheckedRepositoryDriver{})
	})
	sqlDB, err := sql.Open("db_spec_checked_test", "")
	if err != nil {
		t.Fatalf("open fake sql db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	db, err := gorm.Open(postgres.New(postgres.Config{Conn: sqlDB}), &gorm.Config{
		DryRun:               true,
		DisableAutomaticPing: true,
	})
	if err != nil {
		t.Fatalf("open dry-run db: %v", err)
	}
	return db
}

type specCheckedRepositoryDriver struct{}

var specCheckedRepositoryDriverOnce sync.Once

type adaptValueBuilderContract interface {
	Value() string
}

type adaptValueBuilderDep struct{}

func (adaptValueBuilderDep) Value() string { return "ok" }

func (specCheckedRepositoryDriver) Open(string) (driver.Conn, error) {
	return specCheckedRepositoryConn{}, nil
}

type specCheckedRepositoryConn struct{}

func (specCheckedRepositoryConn) Prepare(string) (driver.Stmt, error) {
	return specCheckedRepositoryStmt{}, nil
}
func (specCheckedRepositoryConn) Close() error              { return nil }
func (specCheckedRepositoryConn) Begin() (driver.Tx, error) { return specCheckedRepositoryTx{}, nil }

type specCheckedRepositoryStmt struct{}

func (specCheckedRepositoryStmt) Close() error  { return nil }
func (specCheckedRepositoryStmt) NumInput() int { return -1 }
func (specCheckedRepositoryStmt) Exec([]driver.Value) (driver.Result, error) {
	return specCheckedRepositoryResult(0), nil
}
func (specCheckedRepositoryStmt) Query([]driver.Value) (driver.Rows, error) {
	return specCheckedRepositoryRows{}, nil
}
func (specCheckedRepositoryStmt) ExecContext(context.Context, []driver.NamedValue) (driver.Result, error) {
	return specCheckedRepositoryResult(0), nil
}
func (specCheckedRepositoryStmt) QueryContext(context.Context, []driver.NamedValue) (driver.Rows, error) {
	return specCheckedRepositoryRows{}, nil
}

type specCheckedRepositoryTx struct{}

func (specCheckedRepositoryTx) Commit() error   { return nil }
func (specCheckedRepositoryTx) Rollback() error { return nil }

type specCheckedRepositoryResult int64

func (r specCheckedRepositoryResult) LastInsertId() (int64, error) { return int64(r), nil }
func (r specCheckedRepositoryResult) RowsAffected() (int64, error) { return int64(r), nil }

type specCheckedRepositoryRows struct{}

func (specCheckedRepositoryRows) Columns() []string         { return []string{"id"} }
func (specCheckedRepositoryRows) Close() error              { return nil }
func (specCheckedRepositoryRows) Next([]driver.Value) error { return io.EOF }
