package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunResourceDefinitionFieldgenEmitsRelations(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module github.com/yourorg/example\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	input := resourceDefinitionInput{
		PackageName: "order",
		ModulePath:  "github.com/yourorg/example",
		Resource: metadataResourceDefinition{
			Name:       "Order",
			TableName:  "orders",
			PrimaryKey: "id",
			Fields: map[string]metadataFieldDefinition{
				"id": {
					Name:         "ID",
					JSONName:     "id",
					DBColumn:     "id",
					DataType:     "STRING",
					GoType:       "string",
					GORMOptions:  "primaryKey;size:36",
					Responseable: true,
					Selectable:   true,
				},
			},
			Relationships: map[string]metadataRelationshipDefinition{
				"items": {
					Name:           "items",
					FieldName:      "Items",
					TargetResource: "OrderItem",
					TargetPackage:  "orderitem",
					ResponseMapper: "orderitem.OrderItemToResponse",
					Collection:     true,
					RelationType:   "ONE_TO_MANY",
					JoinType:       "LEFT",
					JoinConfig: metadataJoinConfig{
						SourceColumn: "orders.id",
						TargetColumn: "order_id",
					},
					Selectable: true,
				},
			},
		},
	}
	inputPath := filepath.Join(dir, "order.json")
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal input: %v", err)
	}
	if err := os.WriteFile(inputPath, data, 0o644); err != nil {
		t.Fatalf("write input: %v", err)
	}

	outDir := filepath.Join(dir, "internal", "domain", "order")
	if err := runResourceDefinitionFieldgen(fieldgenOptions{
		TypeName:     "Order",
		OutDir:       outDir,
		DTOImport:    "github.com/yourorg/example/internal/api/httpapi/dto",
		DTOOut:       filepath.Join(dir, "internal", "api", "httpapi", "dto"),
		ResourceJSON: inputPath,
	}); err != nil {
		t.Fatalf("run resource definition fieldgen: %v", err)
	}

	entityBody, err := os.ReadFile(filepath.Join(outDir, "entity.gen.go"))
	if err != nil {
		t.Fatalf("read entity.gen.go: %v", err)
	}
	entityText := string(entityBody)
	for _, want := range []string{
		"internal/domain/orderitem",
		"Items []orderitem.OrderItem",
		`gorm:"foreignKey:OrderID"`,
	} {
		if !strings.Contains(entityText, want) {
			t.Fatalf("expected %q in entity.gen.go:\n%s", want, entityText)
		}
	}

	mapperBody, err := os.ReadFile(filepath.Join(outDir, "mapper.gen.go"))
	if err != nil {
		t.Fatalf("read mapper.gen.go: %v", err)
	}
	mapperText := string(mapperBody)
	for _, want := range []string{
		"orderitem.OrderItemToResponse",
		"resp.Items = Items",
	} {
		if !strings.Contains(mapperText, want) {
			t.Fatalf("expected %q in mapper.gen.go:\n%s", want, mapperText)
		}
	}

	relationsBody, err := os.ReadFile(filepath.Join(outDir, "relations.gen.go"))
	if err != nil {
		t.Fatalf("read relations.gen.go: %v", err)
	}
	relationsText := string(relationsBody)
	for _, want := range []string{
		`defs["items"] = orderitem.ResourceDefinition`,
		`Set: func(item *Order, items []orderitem.OrderItem) { item.Items = items }`,
	} {
		if !strings.Contains(relationsText, want) {
			t.Fatalf("expected %q in relations.gen.go:\n%s", want, relationsText)
		}
	}

	fieldMetaBody, err := os.ReadFile(filepath.Join(outDir, "field_meta.gen.go"))
	if err != nil {
		t.Fatalf("read field_meta.gen.go: %v", err)
	}
	if !strings.Contains(string(fieldMetaBody), "FieldID: {") {
		t.Fatalf("resource-definition generation must refresh field metadata:\n%s", fieldMetaBody)
	}
}
