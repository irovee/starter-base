package dbtest

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"
	"gorm.io/gorm"
)

// SchemaCatalogFingerprintVersionV3 is the parser-backed PostgreSQL 18 schema
// receipt. It starts from PostgreSQL's public catalog deparsers used by v2 and
// canonicalizes only SQL fragments emitted by those deparsers. It never reads
// pg_node_tree and never accepts application-provided SQL.
const SchemaCatalogFingerprintVersionV3 = "base.postgresql-schema-catalog-fingerprint.v3"

const schemaFingerprintV3Parser = "pg_query_go/v6.2.2"

// PostgreSQLSchemaCatalogFingerprintV3 returns a fail-closed semantic receipt
// for PostgreSQL 18 logical backup/restore evidence.
func PostgreSQLSchemaCatalogFingerprintV3(ctx context.Context, db *gorm.DB, schema string) (SchemaFingerprint, error) {
	return postgreSQLSchemaCatalogFingerprintV3(ctx, db, schema, "")
}

// PostgreSQLSchemaCatalogFingerprintV3ForRevision binds the semantic receipt to
// a caller-supplied restore revision using the same validation as v2.
func PostgreSQLSchemaCatalogFingerprintV3ForRevision(ctx context.Context, db *gorm.DB, schema, restoreRevision string) (SchemaFingerprint, error) {
	if err := validateSchemaFingerprintRestoreRevision(restoreRevision); err != nil {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint v3: restore revision: %w", err)
	}
	return postgreSQLSchemaCatalogFingerprintV3(ctx, db, schema, restoreRevision)
}

func postgreSQLSchemaCatalogFingerprintV3(ctx context.Context, db *gorm.DB, schema, restoreRevision string) (SchemaFingerprint, error) {
	base, err := postgreSQLSchemaCatalogFingerprintV2(ctx, db, schema, restoreRevision)
	if err != nil {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint v3: public catalog projection: %w", err)
	}
	records := make([]string, 0, len(base.Records)+1)
	for _, record := range base.Records {
		if record == "version|"+SchemaCatalogFingerprintVersionV2 {
			records = append(records, "version|"+SchemaCatalogFingerprintVersionV3)
			continue
		}
		canonical, err := canonicalizeSchemaCatalogRecord(record)
		if err != nil {
			return SchemaFingerprint{}, err
		}
		records = append(records, canonical)
	}
	records = append(records, "parser|"+schemaFingerprintV3Parser)
	sort.Strings(records)
	return schemaFingerprintFromRecords(SchemaCatalogFingerprintVersionV3, records), nil
}

func canonicalizeSchemaCatalogRecord(record string) (string, error) {
	prefix, body, found := strings.Cut(record, "|")
	if !found || body == "" {
		return record, nil
	}
	if prefix != "table" && prefix != "type" && prefix != "column" && prefix != "constraint" && prefix != "domain_constraint" && prefix != "index" {
		return record, nil
	}
	var value map[string]any
	if err := json.Unmarshal([]byte(body), &value); err != nil {
		return "", fmt.Errorf("schema fingerprint v3: decode %s catalog record: %w", prefix, err)
	}
	for key, raw := range value {
		text, ok := raw.(string)
		if !ok || text == "" {
			continue
		}
		canonical, applies, err := canonicalSchemaSQL(prefix, key, text)
		if err != nil {
			return "", err
		}
		if applies {
			value[key] = canonical
		}
	}
	if attributes, ok := value["attributes"].([]any); ok {
		for index, raw := range attributes {
			attribute, ok := raw.(map[string]any)
			if !ok {
				return "", fmt.Errorf("schema fingerprint v3: index attribute %d has invalid catalog shape", index)
			}
			definition, ok := attribute["definition"].(string)
			if !ok || definition == "" {
				continue
			}
			canonical, err := canonicalSQL("CREATE INDEX receipt_index ON receipt_table (" + definition + ")")
			if err != nil {
				return "", fmt.Errorf("schema fingerprint v3: index attribute: %w", err)
			}
			attribute["definition"] = canonical
			attributes[index] = attribute
		}
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("schema fingerprint v3: encode %s catalog record: %w", prefix, err)
	}
	return prefix + "|" + string(encoded), nil
}

func canonicalSchemaSQL(recordType, field, value string) (string, bool, error) {
	var statement string
	switch {
	case field == "default_definition":
		statement = "SELECT " + value
	case recordType == "constraint":
		if field != "definition" {
			return value, false, nil
		}
		if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(value)), "NOT NULL") {
			parts := strings.Fields(value)
			if len(parts) != 3 || !strings.EqualFold(parts[0], "NOT") || !strings.EqualFold(parts[1], "NULL") {
				return "", false, fmt.Errorf("schema fingerprint v3: constraint.definition %q: invalid PostgreSQL named NOT NULL definition", value)
			}
			statement = "CREATE TABLE receipt_table (receipt_column integer CONSTRAINT " + parts[2] + " NOT NULL)"
		} else {
			statement = "CREATE TABLE receipt_table (" + value + ")"
		}
	case recordType == "domain_constraint":
		if field != "definition" {
			return value, false, nil
		}
		statement = "CREATE DOMAIN receipt_domain AS integer " + value
	case recordType == "index" && field == "predicate_definition":
		statement = "SELECT " + value
	case recordType == "table" && field == "partition_key":
		statement = "CREATE TABLE receipt_table (receipt_column integer) PARTITION BY " + value
	case recordType == "table" && field == "partition_bound":
		statement = "CREATE TABLE receipt_child PARTITION OF receipt_parent " + value
	default:
		return value, false, nil
	}
	canonical, err := canonicalSQL(statement)
	if err != nil {
		return "", false, fmt.Errorf("schema fingerprint v3: %s.%s %q: %w", recordType, field, value, err)
	}
	return canonical, true, nil
}

func canonicalSQL(statement string) (string, error) {
	tree, err := pg_query.Parse(statement)
	if err != nil {
		return "", fmt.Errorf("parse trusted PostgreSQL catalog SQL: %w", err)
	}
	if len(tree.Stmts) != 1 {
		return "", fmt.Errorf("parse trusted PostgreSQL catalog SQL: statements=%d, want 1", len(tree.Stmts))
	}
	normalizeRedundantTextArrayElementCasts(tree.ProtoReflect())
	canonical, err := pg_query.Deparse(tree)
	if err != nil {
		return "", fmt.Errorf("deparse trusted PostgreSQL catalog SQL: %w", err)
	}
	return strings.TrimSpace(canonical), nil
}

// normalizeRedundantTextArrayElementCasts removes only PostgreSQL restore's
// redundant immediate ::text casts inside an explicitly ::text[] array cast.
// The parse tree is from PostgreSQL's catalog deparsers; no untrusted SQL is
// accepted. Other casts stay intact so type changes remain receipt-visible.
func normalizeRedundantTextArrayElementCasts(message protoreflect.Message) {
	if node, ok := message.Interface().(*pg_query.Node); ok {
		if cast := node.GetTypeCast(); cast != nil && isTextArrayType(cast.TypeName) {
			if array := cast.Arg.GetAArrayExpr(); array != nil {
				if arrayElementsAreVarcharCasts(array) {
					node.Node = cast.Arg.Node
				} else {
					for index, element := range array.Elements {
						if elementCast := element.GetTypeCast(); elementCast != nil && isTextType(elementCast.TypeName) {
							array.Elements[index] = elementCast.Arg
						}
					}
				}
			}
		}
		if array := node.GetAArrayExpr(); array != nil {
			normalizeVarcharTextArrayElements(array)
		}
	}
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		if field.IsList() {
			list := value.List()
			for index := 0; index < list.Len(); index++ {
				if child := list.Get(index).Message(); child.IsValid() {
					normalizeRedundantTextArrayElementCasts(child)
				}
			}
			return true
		}
		if field.Kind() == protoreflect.MessageKind {
			if child := value.Message(); child.IsValid() {
				normalizeRedundantTextArrayElementCasts(child)
			}
		}
		return true
	})
}

func arrayElementsAreVarcharCasts(array *pg_query.A_ArrayExpr) bool {
	if len(array.Elements) == 0 {
		return false
	}
	for _, element := range array.Elements {
		cast := element.GetTypeCast()
		if cast == nil || !isVarcharType(cast.TypeName) {
			return false
		}
	}
	return true
}

func normalizeVarcharTextArrayElements(array *pg_query.A_ArrayExpr) {
	if len(array.Elements) == 0 {
		return
	}
	for _, element := range array.Elements {
		textCast := element.GetTypeCast()
		if textCast == nil || !isTextType(textCast.TypeName) {
			return
		}
		varcharCast := textCast.Arg.GetTypeCast()
		if varcharCast == nil || !isVarcharType(varcharCast.TypeName) {
			return
		}
	}
	for index, element := range array.Elements {
		array.Elements[index] = element.GetTypeCast().Arg
	}
}

func isTextArrayType(typeName *pg_query.TypeName) bool {
	return typeName != nil && len(typeName.ArrayBounds) > 0 && isTextType(typeName)
}

func isTextType(typeName *pg_query.TypeName) bool {
	return isNamedType(typeName, "text")
}

func isVarcharType(typeName *pg_query.TypeName) bool {
	return isNamedType(typeName, "varchar")
}

func isNamedType(typeName *pg_query.TypeName, name string) bool {
	if typeName == nil || len(typeName.Names) == 0 {
		return false
	}
	last := typeName.Names[len(typeName.Names)-1].GetString_()
	return last != nil && strings.EqualFold(last.Sval, name)
}
