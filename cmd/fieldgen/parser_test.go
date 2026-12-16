package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"testing"
)

func TestEntityGORMTagPreservesMultipleIndexSpecs(t *testing.T) {
	field := fieldInfo{
		Column:      "tenant_id",
		Unique:      true,
		UniqueSpecs: []indexSpec{{Name: "uniq_resource_tenant_id"}, {Name: "uniq_resource_delivery", Priority: 1}},
		Index:       true,
		IndexSpecs:  []indexSpec{{Name: "idx_resource_tenant"}, {Name: "idx_resource_claim", Priority: 2}},
	}
	want := `gorm:"column:tenant_id;uniqueIndex:uniq_resource_tenant_id;uniqueIndex:uniq_resource_delivery,priority:1;index:idx_resource_tenant;index:idx_resource_claim,priority:2"`
	if got := entityGORMTag(field); got != want {
		t.Fatalf("entityGORMTag() = %q, want %q", got, want)
	}
}

func TestEntityGORMTagEscapesQuotedJSONDefault(t *testing.T) {
	field := fieldInfo{
		Column:      "policy",
		DataType:    "JSON",
		GormType:    "jsonb",
		GormNotNull: true,
		GormDefault: "'{\"schema_version\":1,\"mode\":\"none\"}'",
	}
	want := `column:policy;type:jsonb;serializer:json;not null;default:'{"schema_version":1,"mode":"none"}'`
	if got := reflect.StructTag(entityGORMTag(field)).Get("gorm"); got != want {
		t.Fatalf("decoded gorm tag = %q, want %q", got, want)
	}
}

func TestParseGormAttrsIndexesAndForeignKey(t *testing.T) {
	attrs := parseGormAttrs("column:author_id;type:varchar;size:36;not null;index:idx_comments_author,priority:2;uniqueIndex:uniq_comments_author_doc,priority:1,where:external_key <> '';fk:authors.id;on_delete:cascade;on_update:restrict")

	if attrs.Column != "author_id" {
		t.Fatalf("Column = %q, want author_id", attrs.Column)
	}
	if attrs.Type != "varchar" || attrs.Size != "36" || !attrs.NotNull {
		t.Fatalf("unexpected type/size/not-null attrs: %+v", attrs)
	}
	if !attrs.Index || attrs.IndexName != "idx_comments_author" || attrs.IndexPriority != 2 {
		t.Fatalf("unexpected index attrs: %+v", attrs)
	}
	if !attrs.Unique || attrs.UniqueIndex != "uniq_comments_author_doc" || attrs.UniquePriority != 1 {
		t.Fatalf("unexpected unique attrs: %+v", attrs)
	}
	if len(attrs.UniqueSpecs) != 1 || attrs.UniqueSpecs[0].Where != "external_key <> ''" {
		t.Fatalf("unexpected unique predicate: %+v", attrs.UniqueSpecs)
	}
	if attrs.FKTable != "authors" || attrs.FKColumn != "id" || attrs.FKOnDelete != "cascade" || attrs.FKOnUpdate != "restrict" {
		t.Fatalf("unexpected FK attrs: %+v", attrs)
	}
}

func TestParseGormAttrsCompositeTenantForeignKey(t *testing.T) {
	attrs := parseGormAttrs("type:uuid;fk_columns:model_id,tenant_id;fk:ai_models(id,tenant_id);on_delete:restrict;on_update:restrict")
	if len(attrs.FKLocalColumns) != 2 || attrs.FKLocalColumns[0] != "model_id" || attrs.FKLocalColumns[1] != "tenant_id" {
		t.Fatalf("unexpected local columns: %#v", attrs.FKLocalColumns)
	}
	if len(attrs.FKColumns) != 2 || attrs.FKColumns[0] != "id" || attrs.FKColumns[1] != "tenant_id" || attrs.FKTable != "ai_models" {
		t.Fatalf("unexpected target: %#v", attrs)
	}
}

func TestParseRelationTagHasManyDefaults(t *testing.T) {
	expr := &ast.ArrayType{Elt: &ast.SelectorExpr{X: ast.NewIdent("comment"), Sel: ast.NewIdent("Comment")}}

	rel, ok := parseRelationTag("Comments", expr, "alias=comments;join_remote=document_id;select_columns=id,body;exclude=compact,summary")
	if !ok {
		t.Fatal("parseRelationTag returned ok=false")
	}
	if rel.Kind != "has_many" || rel.Alias != "comments" || rel.JoinAlias != "Comments" {
		t.Fatalf("unexpected relation defaults: %+v", rel)
	}
	if rel.JoinTable != "comment.TableName" || rel.PkgName != "comment" || rel.TypeName != "Comment" || !rel.IsSlice {
		t.Fatalf("unexpected relation target: %+v", rel)
	}
	if rel.JoinRemote != "document_id" {
		t.Fatalf("JoinRemote = %q, want document_id", rel.JoinRemote)
	}
	if got := len(rel.SelectColumns); got != 2 {
		t.Fatalf("len(SelectColumns) = %d, want 2", got)
	}
	if got := len(rel.ExcludeProfiles); got != 2 {
		t.Fatalf("len(ExcludeProfiles) = %d, want 2", got)
	}
}

func TestAnnotationParsers(t *testing.T) {
	doc := &ast.CommentGroup{List: []*ast.Comment{
		{Text: "// pagination: mode=cursor;cursor=created_at;desc=true"},
		{Text: "// tenant: enabled=true;column=org_id;required=false;header=X-ORG-ID"},
		{Text: "// soft_delete: enabled=true;column=archived;mode=bool;include_param=include_archived"},
		{Text: "// eav: enabled=true;entity=documents"},
	}}
	fields := []fieldInfo{{Name: "OrgID", Column: "org_id"}, {Name: "Archived", Column: "archived", TypeExpr: ast.NewIdent("bool")}}

	pagination := parsePagination(doc)
	if pagination.Mode != "cursor" || pagination.CursorCol != "created_at" || !pagination.CursorDesc {
		t.Fatalf("unexpected pagination: %+v", pagination)
	}
	tenant := parseTenant(doc, fields)
	if !tenant.Enabled || tenant.Column != "org_id" || tenant.Required || tenant.Header != "X-ORG-ID" || tenant.FieldName != "OrgID" {
		t.Fatalf("unexpected tenant config: %+v", tenant)
	}
	softDelete := parseSoftDelete(doc, fields)
	if !softDelete.Enabled || softDelete.Column != "archived" || softDelete.Mode != "bool" || softDelete.IncludeParam != "include_archived" {
		t.Fatalf("unexpected soft-delete config: %+v", softDelete)
	}
	eav := parseEAVable(doc, "fallback")
	if !eav.Enabled || eav.EntityName != "documents" {
		t.Fatalf("unexpected EAV config: %+v", eav)
	}
}

func TestParseManualResourceDefinition(t *testing.T) {
	src := `package sample

import "github.com/irovee/starter-base/basemetadata"

var ResourceDefinition = basemetadata.ResourceDefinition{
	Fields: map[string]basemetadata.FieldDefinition{
		"email": {
			Name: "Email",
			JSONName: "email",
			DBColumn: "email",
			DataType: basemetadata.STRING,
			GoType: "string",
			GORMOptions: "size:255;not null;uniqueIndex:uniq_authors_email",
			Creatable: true,
			Updatable: true,
				Patchable: true,
				Filterable: true,
				Sortable: true,
				Selectable: true,
			Required: true,
			Responseable: true,
		},
	},
	Relationships: map[string]basemetadata.RelationshipDefinition{
		"comments": {
			Name: "comments",
			FieldName: "Comments",
			TargetResource: "Comment",
			TargetPackage: "comment",
			ResponseMapper: "comment.CommentToResponse",
			Collection: true,
			RelationType: basemetadata.ONE_TO_MANY,
			JoinConfig: basemetadata.JoinConfig{
				SourceColumn: "authors.id",
				TargetColumn: "author_id",
			},
		},
	},
	EAV: &basemetadata.EAVDefinition{
		Enabled: true,
		EntityName: "authors",
	},
}`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "resource.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	pkg := &ast.Package{Name: file.Name.Name, Files: map[string]*ast.File{"resource.go": file}}

	fields, relationships, eav, found, err := parseManualResourceDefinition(pkg)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("manual ResourceDefinition not found")
	}
	email := fields["Email"]
	if email.JSONName != "email" || email.DBColumn != "email" || email.DataType != "STRING" || !email.Required || !email.Filterable {
		t.Fatalf("unexpected email definition: %+v", email)
	}
	rel := relationships["comments"]
	if rel.FieldName != "Comments" || rel.TargetPackage != "comment" || !rel.Collection || rel.SourceColumn != "authors.id" || rel.TargetColumn != "author_id" {
		t.Fatalf("unexpected relationship definition: %+v", rel)
	}
	if !eav.Enabled || eav.EntityName != "authors" {
		t.Fatalf("unexpected EAV definition: %+v", eav)
	}
}
