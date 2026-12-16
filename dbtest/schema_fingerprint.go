package dbtest

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// SchemaCatalogFingerprintVersion identifies the exact PostgreSQL catalog projection.
// The projection is intentionally PostgreSQL-major-version-bound: stored
// expression trees contain built-in type/operator identities whose meaning is
// stable within one major-version logical-backup/restore boundary.
const SchemaCatalogFingerprintVersion = "base.postgresql-schema-catalog-fingerprint.v1"

// SchemaFingerprint is a deterministic, lossless catalog receipt. Records are
// retained so a failed comparison can identify the first structural drift. A
// mismatch is not by itself proof of semantic inequality because PostgreSQL can
// reparse equivalent CHECK expressions into different stored node trees.
type SchemaFingerprint struct {
	Version string
	SHA256  string
	Records []string
}

// PostgreSQLSchemaCatalogFingerprint projects a PostgreSQL 18 schema from
// pg_catalog. Object OIDs, generated object names, and catalog row order are
// excluded. The selected schema is represented as $schema so equivalent
// schemas can be compared across databases or schema names.
//
// Expression trees are not text-normalized. PostgreSQL's stored node tree is
// authoritative for defaults, checks, expression indexes, and predicates;
// accepting textual rewrites here could mask a changed cast, operator, or
// collation. Consequently this contract compares databases restored into the
// same PostgreSQL 18 engine boundary, as required by the Phase 1D PG18 gate.
func PostgreSQLSchemaCatalogFingerprint(ctx context.Context, db *gorm.DB, schema string) (SchemaFingerprint, error) {
	if db == nil {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint: nil database")
	}
	schema = strings.TrimSpace(schema)
	if schema == "" {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint: schema is required")
	}

	var major int
	if err := db.WithContext(ctx).Raw(`SELECT current_setting('server_version_num')::integer / 10000`).Scan(&major).Error; err != nil {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint: PostgreSQL version: %w", err)
	}
	if major != 18 {
		return SchemaFingerprint{}, fmt.Errorf("schema fingerprint: PostgreSQL major=%d, want 18", major)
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
		if err := db.WithContext(ctx).Raw(query, schema).Scan(&count).Error; err != nil {
			return SchemaFingerprint{}, fmt.Errorf("schema fingerprint: count %s: %w", label, err)
		}
		if count != 0 {
			return SchemaFingerprint{}, fmt.Errorf("schema fingerprint: %s=%d", label, count)
		}
	}

	queries := []string{
		`SELECT 'table|' || jsonb_build_object(
			'name', c.relname, 'kind', c.relkind, 'persistence', c.relpersistence,
			'partitioned', c.relkind='p', 'partition_bound', COALESCE(pg_get_expr(c.relpartbound,c.oid,false),'')
		)::text
		FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
		WHERE n.nspname=? AND c.relkind IN ('r','p')`,
		`SELECT 'column|' || jsonb_build_object(
			'table', c.relname, 'name', a.attname,
			'position', row_number() OVER (PARTITION BY c.oid ORDER BY a.attnum),
			'type', format_type(a.atttypid,a.atttypmod), 'not_null', a.attnotnull,
			'identity', a.attidentity, 'generated', a.attgenerated,
			'collation', CASE WHEN a.attcollation=0 THEN '' ELSE cn.nspname||'.'||co.collname END,
			'default_expression', COALESCE(pg_get_expr(ad.adbin,ad.adrelid,false),'')
		)::text
		FROM pg_attribute a
		JOIN pg_class c ON c.oid=a.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace
		LEFT JOIN pg_attrdef ad ON ad.adrelid=a.attrelid AND ad.adnum=a.attnum
		LEFT JOIN pg_collation co ON co.oid=a.attcollation LEFT JOIN pg_namespace cn ON cn.oid=co.collnamespace
		WHERE n.nspname=? AND c.relkind IN ('r','p') AND a.attnum>0 AND NOT a.attisdropped`,
		`SELECT 'constraint|' || jsonb_build_object(
			'table', c.relname, 'type', con.contype,
			'columns', COALESCE((SELECT jsonb_agg(a.attname ORDER BY k.ordinality) FROM unnest(con.conkey) WITH ORDINALITY k(attnum,ordinality) JOIN pg_attribute a ON a.attrelid=con.conrelid AND a.attnum=k.attnum),'[]'::jsonb),
			'reference_schema', CASE WHEN rn.nspname=$1 THEN '$schema' ELSE COALESCE(rn.nspname,'') END,
			'reference_table', COALESCE(rc.relname,''),
			'reference_columns', COALESCE((SELECT jsonb_agg(a.attname ORDER BY k.ordinality) FROM unnest(con.confkey) WITH ORDINALITY k(attnum,ordinality) JOIN pg_attribute a ON a.attrelid=con.confrelid AND a.attnum=k.attnum),'[]'::jsonb),
			'check_tree', COALESCE(con.conbin::text,''), 'deferrable', con.condeferrable,
			'deferred', con.condeferred, 'validated', con.convalidated, 'no_inherit', con.connoinherit,
			'match', con.confmatchtype, 'on_update', con.confupdtype, 'on_delete', con.confdeltype
		)::text
		FROM pg_constraint con
		JOIN pg_class c ON c.oid=con.conrelid JOIN pg_namespace n ON n.oid=c.relnamespace
		LEFT JOIN pg_class rc ON rc.oid=con.confrelid LEFT JOIN pg_namespace rn ON rn.oid=rc.relnamespace
		WHERE n.nspname=$1`,
		`SELECT 'index|' || jsonb_build_object(
			'table', c.relname, 'access_method', am.amname, 'unique', i.indisunique,
			'primary', i.indisprimary, 'exclusion', i.indisexclusion, 'immediate', i.indimmediate,
			'valid', i.indisvalid, 'ready', i.indisready, 'nulls_not_distinct', i.indnullsnotdistinct,
			'keys', (SELECT jsonb_agg(jsonb_build_object(
				'position', k.ordinality, 'definition', pg_get_indexdef(i.indexrelid,k.ordinality,false),
				'option', (i.indoption::smallint[])[k.ordinality],
				'opclass', opn.nspname||'.'||op.opcname,
				'collation', CASE WHEN col.oid IS NULL THEN '' ELSE coln.nspname||'.'||col.collname END
			) ORDER BY k.ordinality)
			FROM generate_series(1,i.indnkeyatts) k(ordinality)
			JOIN pg_opclass op ON op.oid=(i.indclass::oid[])[k.ordinality]
			JOIN pg_namespace opn ON opn.oid=op.opcnamespace
			LEFT JOIN pg_collation col ON col.oid=(i.indcollation::oid[])[k.ordinality]
			LEFT JOIN pg_namespace coln ON coln.oid=col.collnamespace),
			'predicate_tree', COALESCE(i.indpred::text,'')
		)::text
		FROM pg_index i JOIN pg_class x ON x.oid=i.indexrelid
		JOIN pg_class c ON c.oid=i.indrelid JOIN pg_namespace n ON n.oid=c.relnamespace
		JOIN pg_am am ON am.oid=x.relam WHERE n.nspname=?`,
		`SELECT 'extension|' || jsonb_build_object(
			'name', e.extname, 'version', e.extversion, 'relocatable', e.extrelocatable,
			'schema', CASE WHEN n.nspname=? THEN '$schema' ELSE n.nspname END
		)::text FROM pg_extension e JOIN pg_namespace n ON n.oid=e.extnamespace`,
	}
	records := []string{"version|" + SchemaCatalogFingerprintVersion, "postgres_major|18"}
	for _, query := range queries {
		var values []string
		if err := db.WithContext(ctx).Raw(query, schema).Pluck("?column?", &values).Error; err != nil {
			return SchemaFingerprint{}, fmt.Errorf("schema fingerprint: project catalog: %w", err)
		}
		records = append(records, values...)
	}
	sort.Strings(records)
	digest := sha256.Sum256([]byte(strings.Join(records, "\n")))
	return SchemaFingerprint{Version: SchemaCatalogFingerprintVersion, SHA256: fmt.Sprintf("%x", digest[:]), Records: records}, nil
}

func schemaFingerprintFromRecords(version string, records []string) SchemaFingerprint {
	digest := sha256.Sum256([]byte(strings.Join(records, "\n")))
	return SchemaFingerprint{Version: version, SHA256: fmt.Sprintf("%x", digest[:]), Records: records}
}
