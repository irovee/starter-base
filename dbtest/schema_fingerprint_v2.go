package dbtest

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// SchemaCatalogFingerprintVersionV2 identifies the candidate PostgreSQL 18
// catalog projection. Unlike v1, v2 never hashes PostgreSQL's private node-tree
// serialization. Expressions are rendered by PostgreSQL's typed deparsers on a
// transaction-local search path containing only the selected schema and
// pg_catalog. This makes self-references independent of the selected schema
// name without rewriting literals or identifiers in application code.
const SchemaCatalogFingerprintVersionV2 = "base.postgresql-schema-catalog-fingerprint.v2"

const maxSchemaFingerprintRestoreRevisionBytes = 200

// PostgreSQLSchemaCatalogFingerprintV2 returns a deterministic PostgreSQL 18
// candidate schema receipt for logical backup/restore research. V1 remains
// available for consumers that require the original catalog-tree receipt. A
// digest mismatch is structural drift, not by itself semantic inequality.
func PostgreSQLSchemaCatalogFingerprintV2(ctx context.Context, db *gorm.DB, schema string) (SchemaFingerprint, error) {
	return postgreSQLSchemaCatalogFingerprintV2(ctx, db, schema, "")
}

// PostgreSQLSchemaCatalogFingerprintV2ForRevision binds the candidate receipt
// to an explicit migration/restore revision. The revision is caller-owned
// evidence and is never inferred from a module-specific migration table.
func PostgreSQLSchemaCatalogFingerprintV2ForRevision(ctx context.Context, db *gorm.DB, schema, restoreRevision string) (SchemaFingerprint, error) {
	if err := validateSchemaFingerprintRestoreRevision(restoreRevision); err != nil {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint v2: restore revision: %w", err)
	}
	return postgreSQLSchemaCatalogFingerprintV2(ctx, db, schema, restoreRevision)
}

func validateSchemaFingerprintRestoreRevision(value string) error {
	if value == "" {
		return fmt.Errorf("is required")
	}
	if len(value) > maxSchemaFingerprintRestoreRevisionBytes {
		return fmt.Errorf("exceeds %d bytes", maxSchemaFingerprintRestoreRevisionBytes)
	}
	for _, character := range []byte(value) {
		if character >= 'A' && character <= 'Z' ||
			character >= 'a' && character <= 'z' ||
			character >= '0' && character <= '9' ||
			strings.ContainsRune("._:/@+-", rune(character)) {
			continue
		}
		return fmt.Errorf("contains character outside [A-Za-z0-9._:/@+-]")
	}
	return nil
}

func postgreSQLSchemaCatalogFingerprintV2(ctx context.Context, db *gorm.DB, schema, restoreRevision string) (SchemaFingerprint, error) {
	if db == nil {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint v2: nil database")
	}
	schema = strings.TrimSpace(schema)
	if schema == "" {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint v2: schema is required")
	}

	var fingerprint SchemaFingerprint
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var major int
		if err := tx.Raw(`SELECT current_setting('server_version_num')::integer / 10000`).Scan(&major).Error; err != nil {
			return fmt.Errorf("PostgreSQL version: %w", err)
		}
		if major != 18 {
			return fmt.Errorf("PostgreSQL major=%d, want 18", major)
		}

		var namespaceCount int64
		if err := tx.Raw(`SELECT count(*) FROM pg_namespace WHERE nspname=?`, schema).Scan(&namespaceCount).Error; err != nil {
			return fmt.Errorf("resolve schema: %w", err)
		}
		if namespaceCount != 1 {
			return fmt.Errorf("schema %q count=%d", schema, namespaceCount)
		}
		// format(%I) is the identifier-safe normalization boundary. SET LOCAL
		// confines it to this receipt transaction and leaves external schemas
		// qualified by PostgreSQL's own deparser.
		if err := tx.Exec(`SELECT pg_catalog.set_config('search_path', pg_catalog.format('%I, pg_catalog', ?::text), true)`, schema).Error; err != nil {
			return fmt.Errorf("set deparse search path: %w", err)
		}

		for label, query := range map[string]string{
			"non-extension-owned routines": `
				SELECT count(*) FROM pg_proc p
				JOIN pg_namespace n ON n.oid=p.pronamespace
				LEFT JOIN pg_depend d ON d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.deptype='e'
				WHERE n.nspname=? AND d.objid IS NULL`,
			"non-internal triggers": `
				SELECT count(*) FROM pg_trigger t
				JOIN pg_class c ON c.oid=t.tgrelid
				JOIN pg_namespace n ON n.oid=c.relnamespace
				WHERE n.nspname=? AND NOT t.tgisinternal`,
		} {
			var count int64
			if err := tx.Raw(query, schema).Scan(&count).Error; err != nil {
				return fmt.Errorf("count %s: %w", label, err)
			}
			if count != 0 {
				return fmt.Errorf("%s=%d", label, count)
			}
		}

		queries := []string{
			`SELECT 'table|' || jsonb_build_object(
				'name', c.relname, 'kind', c.relkind, 'persistence', c.relpersistence,
				'is_partition', c.relispartition,
				'partition_key', COALESCE(pg_get_partkeydef(c.oid),''),
				'partition_bound', COALESCE(pg_get_expr(c.relpartbound,c.oid,false),'')
			)::text
			FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
			WHERE n.nspname=? AND c.relkind IN ('r','p')`,
			`SELECT 'type|' || jsonb_build_object(
				'name', ty.typname, 'kind', ty.typtype, 'category', ty.typcategory,
				'base_schema', CASE WHEN bn.nspname=$1 THEN '$schema' ELSE COALESCE(bn.nspname,'') END,
				'base_type', COALESCE(bt.typname,''), 'base_typmod', ty.typtypmod,
				'not_null', ty.typnotnull, 'default_definition', COALESCE(ty.typdefault,''),
				'collation_schema', CASE WHEN cn.nspname=$1 THEN '$schema' ELSE COALESCE(cn.nspname,'') END,
				'collation', COALESCE(co.collname,''),
				'enum_labels', COALESCE((SELECT jsonb_agg(e.enumlabel ORDER BY e.enumsortorder) FROM pg_enum e WHERE e.enumtypid=ty.oid),'[]'::jsonb)
			)::text
			FROM pg_type ty JOIN pg_namespace n ON n.oid=ty.typnamespace
			LEFT JOIN pg_type bt ON bt.oid=ty.typbasetype LEFT JOIN pg_namespace bn ON bn.oid=bt.typnamespace
			LEFT JOIN pg_collation co ON co.oid=ty.typcollation LEFT JOIN pg_namespace cn ON cn.oid=co.collnamespace
			WHERE n.nspname=$1 AND ty.typtype IN ('d','e')`,
			`SELECT 'column|' || jsonb_build_object(
				'table', c.relname, 'name', a.attname,
				'position', row_number() OVER (PARTITION BY c.oid ORDER BY a.attnum),
				'type_schema', CASE WHEN tn.nspname=$1 THEN '$schema' ELSE tn.nspname END,
				'type_name', ty.typname, 'type_kind', ty.typtype,
				'type', format_type(a.atttypid,a.atttypmod),
				'array_element_schema', CASE WHEN etn.nspname=$1 THEN '$schema' ELSE COALESCE(etn.nspname,'') END,
				'array_element_type', COALESCE(et.typname,''),
				'not_null', a.attnotnull, 'identity', a.attidentity, 'generated', a.attgenerated,
				'collation_schema', CASE WHEN cn.nspname=$1 THEN '$schema' ELSE COALESCE(cn.nspname,'') END,
				'collation', COALESCE(co.collname,''),
				'default_definition', COALESCE(pg_get_expr(ad.adbin,ad.adrelid,false),'')
			)::text
			FROM pg_attribute a
			JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace
			JOIN pg_type ty ON ty.oid=a.atttypid JOIN pg_namespace tn ON tn.oid=ty.typnamespace
			LEFT JOIN pg_type et ON et.oid=ty.typelem AND ty.typcategory='A'
			LEFT JOIN pg_namespace etn ON etn.oid=et.typnamespace
			LEFT JOIN pg_attrdef ad ON ad.adrelid=a.attrelid AND ad.adnum=a.attnum
			LEFT JOIN pg_collation co ON co.oid=a.attcollation LEFT JOIN pg_namespace cn ON cn.oid=co.collnamespace
			WHERE n.nspname=$1 AND c.relkind IN ('r','p') AND a.attnum>0 AND NOT a.attisdropped`,
			`SELECT 'constraint|' || jsonb_build_object(
				'table', c.relname, 'type', con.contype,
				'columns', COALESCE((SELECT jsonb_agg(a.attname ORDER BY k.ordinality) FROM unnest(con.conkey) WITH ORDINALITY k(attnum,ordinality) JOIN pg_attribute a ON a.attrelid=con.conrelid AND a.attnum=k.attnum),'[]'::jsonb),
				'reference_schema', CASE WHEN rn.nspname=$1 THEN '$schema' ELSE COALESCE(rn.nspname,'') END,
				'reference_table', COALESCE(rc.relname,''),
				'reference_columns', COALESCE((SELECT jsonb_agg(a.attname ORDER BY k.ordinality) FROM unnest(con.confkey) WITH ORDINALITY k(attnum,ordinality) JOIN pg_attribute a ON a.attrelid=con.confrelid AND a.attnum=k.attnum),'[]'::jsonb),
				'definition', pg_get_constraintdef(con.oid,false),
				'deferrable', con.condeferrable, 'deferred', con.condeferred,
				'validated', con.convalidated, 'no_inherit', con.connoinherit,
				'match', con.confmatchtype, 'on_update', con.confupdtype, 'on_delete', con.confdeltype
			)::text
			FROM pg_constraint con
			JOIN pg_class c ON c.oid=con.conrelid JOIN pg_namespace n ON n.oid=c.relnamespace
			LEFT JOIN pg_class rc ON rc.oid=con.confrelid LEFT JOIN pg_namespace rn ON rn.oid=rc.relnamespace
			WHERE n.nspname=$1`,
			`SELECT 'domain_constraint|' || jsonb_build_object(
				'domain', ty.typname, 'type', con.contype,
				'definition', pg_get_constraintdef(con.oid,false),
				'deferrable', con.condeferrable, 'deferred', con.condeferred,
				'validated', con.convalidated, 'no_inherit', con.connoinherit
			)::text
			FROM pg_constraint con JOIN pg_type ty ON ty.oid=con.contypid
			JOIN pg_namespace n ON n.oid=ty.typnamespace WHERE n.nspname=$1`,
			`SELECT 'index|' || jsonb_build_object(
				'table', c.relname, 'access_method', am.amname, 'unique', i.indisunique,
				'primary', i.indisprimary, 'exclusion', i.indisexclusion, 'immediate', i.indimmediate,
				'valid', i.indisvalid, 'ready', i.indisready, 'nulls_not_distinct', i.indnullsnotdistinct,
				'attributes', (SELECT jsonb_agg(jsonb_build_object(
					'position', k.position, 'role', CASE WHEN k.position<=i.indnkeyatts THEN 'key' ELSE 'include' END,
					'definition', pg_get_indexdef(i.indexrelid,k.position,false),
					'option', CASE WHEN k.position<=i.indnkeyatts THEN (i.indoption::smallint[])[k.position-1] ELSE NULL END,
					'opclass_schema', CASE WHEN opn.nspname=$1 THEN '$schema' ELSE COALESCE(opn.nspname,'') END,
					'opclass', COALESCE(op.opcname,''),
					'collation_schema', CASE WHEN coln.nspname=$1 THEN '$schema' ELSE COALESCE(coln.nspname,'') END,
					'collation', COALESCE(col.collname,'')
				) ORDER BY k.position)
				FROM generate_series(1,i.indnatts) k(position)
				LEFT JOIN pg_opclass op ON k.position<=i.indnkeyatts AND op.oid=(i.indclass::oid[])[k.position-1]
				LEFT JOIN pg_namespace opn ON opn.oid=op.opcnamespace
				LEFT JOIN pg_collation col ON k.position<=i.indnkeyatts AND col.oid=(i.indcollation::oid[])[k.position-1]
				LEFT JOIN pg_namespace coln ON coln.oid=col.collnamespace),
				'predicate_definition', COALESCE(pg_get_expr(i.indpred,i.indrelid,false),'')
			)::text
			FROM pg_index i JOIN pg_class x ON x.oid=i.indexrelid
			JOIN pg_class c ON c.oid=i.indrelid JOIN pg_namespace n ON n.oid=c.relnamespace
			JOIN pg_am am ON am.oid=x.relam WHERE n.nspname=$1`,
			`SELECT 'sequence|' || jsonb_build_object(
				'name', c.relname,
				'type_schema', CASE WHEN tn.nspname=$1 THEN '$schema' ELSE tn.nspname END,
				'type', ty.typname, 'start', s.seqstart, 'increment', s.seqincrement,
				'min', s.seqmin, 'max', s.seqmax, 'cache', s.seqcache, 'cycle', s.seqcycle,
				'owner_table', COALESCE(oc.relname,''), 'owner_column', COALESCE(oa.attname,''),
				'ownership', COALESCE(d.deptype::text,'')
			)::text
			FROM pg_sequence s JOIN pg_class c ON c.oid=s.seqrelid JOIN pg_namespace n ON n.oid=c.relnamespace
			JOIN pg_type ty ON ty.oid=s.seqtypid JOIN pg_namespace tn ON tn.oid=ty.typnamespace
			LEFT JOIN pg_depend d ON d.classid='pg_class'::regclass AND d.objid=c.oid AND d.deptype IN ('a','i')
			LEFT JOIN pg_class oc ON oc.oid=d.refobjid LEFT JOIN pg_attribute oa ON oa.attrelid=oc.oid AND oa.attnum=d.refobjsubid
			WHERE n.nspname=$1`,
			`SELECT 'extension|' || jsonb_build_object(
				'name', e.extname, 'version', e.extversion, 'relocatable', e.extrelocatable,
				'schema', CASE WHEN n.nspname=? THEN '$schema' ELSE n.nspname END
			)::text FROM pg_extension e JOIN pg_namespace n ON n.oid=e.extnamespace`,
		}
		records := []string{"version|" + SchemaCatalogFingerprintVersionV2, "postgres_major|18"}
		if restoreRevision != "" {
			records = append(records, "restore_revision|"+restoreRevision)
		}
		for _, query := range queries {
			var values []string
			if err := tx.Raw(query, schema).Pluck("?column?", &values).Error; err != nil {
				return fmt.Errorf("project catalog: %w", err)
			}
			records = append(records, values...)
		}
		sort.Strings(records)
		digest := sha256.Sum256([]byte(strings.Join(records, "\n")))
		fingerprint = SchemaFingerprint{Version: SchemaCatalogFingerprintVersionV2, SHA256: fmt.Sprintf("%x", digest[:]), Records: records}
		return nil
	})
	if err != nil {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint v2: %w", err)
	}
	return fingerprint, nil
}
