package query

import (
	"testing"
	"time"

	"github.com/irovee/starter-base/basemetadata"
)

func TestRelationSelectUsesSelectableProvider(t *testing.T) {
	child := basemetadata.ResourceDefinition{
		Fields: map[string]basemetadata.FieldDefinition{
			"id": {
				JSONName:     "id",
				DBColumn:     "id",
				Selectable:   true,
				Responseable: true,
				Filterable:   false,
			},
			"email": {
				JSONName:     "email",
				DBColumn:     "email",
				Selectable:   true,
				Responseable: true,
				Filterable:   true,
			},
		},
	}
	registry := RelationRegistry{
		Relationships: []Relationship{{Alias: "author", RelationName: "Author"}},
		Providers: map[string]FieldProvider{
			"author": FilterProviderFromDefinition(child),
		},
		SelectProviders: map[string]FieldProvider{
			"author": SelectProviderFromDefinition(child),
		},
	}

	if _, ok := RelationFilterFieldFromRegistry[string]("author", "id", registry); ok {
		t.Fatal("expected id not to be filterable")
	}
	got := RelationSelectColumnFromRegistry("author", "id", registry)
	want := `"Author"."id" AS "Author__id"`
	if got != want {
		t.Fatalf("expected %q, got %q", want, got)
	}
}

func TestValueResolverFromDefinitionCoercesTypedValues(t *testing.T) {
	def := basemetadata.ResourceDefinition{Fields: map[string]basemetadata.FieldDefinition{
		"age": {
			JSONName:   "age",
			DataType:   basemetadata.INTEGER,
			Filterable: true,
		},
		"active": {
			JSONName:   "active",
			DataType:   basemetadata.BOOLEAN,
			Filterable: true,
		},
		"created_at": {
			JSONName:   "created_at",
			DataType:   basemetadata.DATETIME,
			Filterable: true,
		},
		"status": {
			JSONName:   "status",
			DataType:   basemetadata.ENUM,
			Filterable: true,
			Enum: &basemetadata.EnumDefinition{Values: []basemetadata.EnumValue{
				{Value: "ACTIVE"},
				{Value: "DISABLED"},
			}},
		},
	}}
	resolver := ValueResolverFromDefinition(def)

	age, err := resolver("age", Eq, "42")
	if err != nil || age != 42 {
		t.Fatalf("expected integer 42, got %#v err=%v", age, err)
	}
	active, err := resolver("active", Eq, "true")
	if err != nil || active != true {
		t.Fatalf("expected boolean true, got %#v err=%v", active, err)
	}
	createdAt, err := resolver("created_at", Eq, "2026-06-05T10:11:12Z")
	if err != nil {
		t.Fatalf("expected datetime, got err=%v", err)
	}
	if _, ok := createdAt.(time.Time); !ok {
		t.Fatalf("expected time.Time, got %#v", createdAt)
	}
	statuses, err := resolver("status", In, []any{"ACTIVE", "DISABLED"})
	if err != nil {
		t.Fatalf("expected enum list, got err=%v", err)
	}
	items, ok := statuses.([]any)
	if !ok || len(items) != 2 || items[0] != "ACTIVE" || items[1] != "DISABLED" {
		t.Fatalf("expected enum list, got %#v", statuses)
	}
}

func TestValueResolverFromDefinitionRejectsInvalidTypedValues(t *testing.T) {
	def := basemetadata.ResourceDefinition{Fields: map[string]basemetadata.FieldDefinition{
		"age": {
			JSONName:   "age",
			DataType:   basemetadata.INTEGER,
			Filterable: true,
		},
		"status": {
			JSONName:   "status",
			DataType:   basemetadata.ENUM,
			Filterable: true,
			Enum: &basemetadata.EnumDefinition{Values: []basemetadata.EnumValue{
				{Value: "ACTIVE"},
			}},
		},
	}}
	resolver := ValueResolverFromDefinition(def)
	if _, err := resolver("age", Eq, "abc"); err == nil {
		t.Fatal("expected invalid integer error")
	}
	if _, err := resolver("status", Eq, "DISABLED"); err == nil {
		t.Fatal("expected invalid enum error")
	}
}
