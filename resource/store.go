package resource

import (
	"fmt"
	"sort"
	"strings"

	"github.com/irovee/starter-base/metadata"
)

// ColumnRef is one business column in deterministic generation order,
// with every rendering the emitters need. Exported so the EE decorator
// emitter derives scoped SQL from the same source as the OSS emitters:
// same inputs, same derivation, no drift by construction.
type ColumnRef struct {
	// Select is the SELECT expression (with casts, e.g. id::text or
	// COALESCE for nullable uuids). Reserved-word columns are quoted.
	Select string
	// Column is the raw DB column name for INSERT and WHERE clauses,
	// quoted when it collides with a Postgres reserved word.
	Column string
	// GoName is the entity field name for Scan targets and args.
	GoName string
	// Nullable and IsUUID reproduce the OSS NULLIF($n,'')::uuid rule.
	Nullable bool
	IsUUID   bool
	// IsNumeric reports whether the column needs a ::numeric write
	// cast (Go string carrying an exact decimal).
	IsNumeric bool
}

// reservedWords is the Postgres reserved subset that collides with
// carried-over legacy column names (e.g. product_category_assignments
// .primary, quoted in legacy DDL). Quoting is deterministic and
// matches legacy semantics exactly.
var reservedWords = map[string]bool{
	"primary": true, "user": true, "order": true, "group": true,
	"select": true, "table": true, "column": true, "where": true,
	"from": true, "default": true, "check": true, "key": true,
	"references": true, "index": true, "unique": true, "not": true,
	"null": true, "and": true, "or": true, "as": true, "on": true,
	"into": true, "values": true, "set": true, "all": true,
	"any": true, "do": true, "end": true, "for": true,
}

// QI quotes an identifier when it collides with a reserved word.
// Exported so the EE emitter quotes exactly like the OSS emitter.
func QI(s string) string {
	if reservedWords[strings.ToLower(s)] {
		return `"` + s + `"`
	}
	return s
}

// OrderedColumns returns business columns (no id, no audit) sorted by
// key: the single derivation behind OSS SELECT/INSERT lists and EE
// scoped SQL. Author map order never affects output.
func OrderedColumns(r metadata.ResourceDefinition) []ColumnRef {
	keys := []string{}
	for k := range r.Fields {
		if k == "id" || k == "created_at" || k == "updated_at" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []ColumnRef
	for _, k := range keys {
		f := r.Fields[k]
		col := f.DBColumn
		if col == "" {
			col = k
		}
		qcol := QI(col)
		sel := qcol
		switch {
		case f.DataType == metadata.UUID || col == "id" || strings.HasSuffix(col, "_id"):
			sel = qcol + "::text"
			if f.Nullable {
				sel = "COALESCE(" + qcol + "::text,'')"
			}
		case f.DataType == metadata.Vector && !f.Nullable:
			// vector has no pgx native decode into Go string: render text.
			sel = qcol + "::text"
		case f.DataType == metadata.Vector && f.Nullable:
			sel = "COALESCE(" + qcol + "::text,'')"
		case f.Nullable && (f.DataType == metadata.String || f.DataType == metadata.Text || f.DataType == metadata.Enum):
			// Nullable text into a non-pointer Go string: COALESCE to
			// zero so scans never see NULL. Datetime is excluded —
			// nullable timestamps are *time.Time and scan NULL fine.
			sel = "COALESCE(" + qcol + ",'')"
		case f.Nullable && (f.DataType == metadata.Long || f.DataType == metadata.BigInt):
			sel = "COALESCE(" + qcol + ",0)"
		case f.Nullable && f.DataType == metadata.Float:
			sel = "COALESCE(" + qcol + ",0)"
		case f.Nullable && f.DataType == metadata.Boolean:
			sel = "COALESCE(" + qcol + ",false)"
		case f.DataType == metadata.Numeric && !f.Nullable:
			// Exact read: numeric renders as text, scans into the
			// Go string with zero precision loss.
			sel = qcol + "::text"
		case f.DataType == metadata.Numeric && f.Nullable:
			sel = "COALESCE(" + qcol + "::text,'')"
		case f.Nullable && f.DataType == metadata.JSON:
			// Nullable jsonb into a non-pointer Go map: COALESCE
			// to '{}' so scans never see NULL (507 nullable
			// jsonb columns repo-wide hit this).
			sel = "COALESCE(" + qcol + ",'{}')"
		}
		goName := f.Name
		if goName == "" {
			goName = constName(col)
		}
		out = append(out, ColumnRef{Select: sel, Column: qcol, GoName: goName, Nullable: f.Nullable, IsUUID: f.DataType == metadata.UUID, IsNumeric: f.DataType == metadata.Numeric})
	}
	return out
}

// SelectList returns the SELECT expressions and Scan targets for one
// resource: id first, business columns sorted, audit timestamps last.
// Shared with the EE decorator emitter so scoped reads select and scan
// identically to OSS reads — same derivation, no drift.
func SelectList(r metadata.ResourceDefinition) (sels []string, scans []string) {
	sels = append(sels, "id::text")
	scans = append(scans, "&e.ID")
	for _, c := range OrderedColumns(r) {
		sels = append(sels, c.Select)
		scans = append(scans, "&e."+c.GoName)
	}
	sels = append(sels, "created_at", "updated_at")
	scans = append(scans, "&e.CreatedAt", "&e.UpdatedAt")
	return sels, scans
}

// IsPaginated reports whether List takes a limit: resources with
// status/count fields (jobs, logs) paginate; catalogs list all.
// Shared with the EE decorator emitter so scoped reads mirror the
// OSS pagination signature.
func IsPaginated(d metadata.ResourceDefinition) bool { return isPaginated(d) }

// GenerateStore emits store.gen.go for a whole module: shared Store
// shell + one List method per resource. Column names come from field
// definitions (constants in generated code), never literals in hand code.
func GenerateStore(module string, defs []metadata.ResourceDefinition, impBase string) (string, error) {
	for _, d := range defs {
		if err := metadata.Validate(d); err != nil {
			return "", err
		}
	}
	sorted := append([]metadata.ResourceDefinition(nil), defs...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	var b strings.Builder
	b.WriteString("// Code generated by starter-base. DO NOT EDIT.\n")
	fmt.Fprintf(&b, "// Generator: starter-base oss.v1 store for %s\n", module)
	b.WriteString("package store\n\nimport (\n\t\"context\"\n\t\"fmt\"\n\n\t\"github.com/jackc/pgx/v5/pgxpool\"\n")
	for _, d := range sorted {
		fmt.Fprintf(&b, "\t%sdef %q\n", strings.ToLower(d.Name), impBase+"/"+strings.ToLower(d.Name))
	}
	b.WriteString(")\n\n// Store is bound to the shared pool.\ntype Store struct {\n\tpool *pgxpool.Pool\n}\n\n")
	b.WriteString("// New returns a Store bound to the shared pool.\nfunc New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }\n\n")
	b.WriteString("// Pool exposes the pool for coordinator transactions and tests.\nfunc (s *Store) Pool() *pgxpool.Pool { return s.pool }\n")
	for _, d := range sorted {
		alias := strings.ToLower(d.Name) + "def"
		sels, scans := SelectList(d)
		paginated := isPaginated(d)
		if paginated {
			fmt.Fprintf(&b, "\nfunc (s *Store) List%s(ctx context.Context, limit int) ([]%s.%s, error) {\n", plural(d.Name), alias, d.Name)
			b.WriteString("\tif limit <= 0 || limit > 100 {\n\t\tlimit = 20\n\t}\n")
			fmt.Fprintf(&b, "\trows, err := s.pool.Query(ctx, `SELECT %s\n\t\tFROM %s.%s ORDER BY %s LIMIT $1`, limit)\n",
				strings.Join(sels, ", "), module, strings.ToLower(d.TableName), orderBy(d))
		} else {
			fmt.Fprintf(&b, "\nfunc (s *Store) List%s(ctx context.Context) ([]%s.%s, error) {\n", plural(d.Name), alias, d.Name)
			fmt.Fprintf(&b, "\trows, err := s.pool.Query(ctx, `SELECT %s\n\t\tFROM %s.%s ORDER BY %s`)\n",
				strings.Join(sels, ", "), module, strings.ToLower(d.TableName), orderBy(d))
		}
		b.WriteString("\tif err != nil {\n")
		fmt.Fprintf(&b, "\t\treturn nil, fmt.Errorf(\"store: list %s: %%w\", err)\n\t}\n", strings.ToLower(d.Name))
		b.WriteString("\tdefer rows.Close()\n")
		fmt.Fprintf(&b, "\tvar out []%s.%s\n\tfor rows.Next() {\n\t\tvar e %s.%s\n", alias, d.Name, alias, d.Name)
		fmt.Fprintf(&b, "\t\tif err := rows.Scan(%s); err != nil {\n", strings.Join(scans, ", "))
		fmt.Fprintf(&b, "\t\t\treturn nil, fmt.Errorf(\"store: scan %s: %%w\", err)\n\t\t}\n", strings.ToLower(d.Name))
		b.WriteString("\t\tout = append(out, e)\n\t}\n\treturn out, rows.Err()\n}\n")
	}
	return b.String(), nil
}

// isVowel reports ASCII vowels for pluralization (consonant + y ->
// ies, vowel + y -> +s).
func isVowel(c byte) bool {
	switch c {
	case 'a', 'e', 'i', 'o', 'u', 'A', 'E', 'I', 'O', 'U':
		return true
	}
	return false
}

// kebab turns SendJob into send-job for URL segments.
// Kebab turns SendJob into send-job for URL segments. Shared with the
// EE API emitter so scoped routes match OSS routes exactly.
func Kebab(s string) string { return kebab(s) }

func kebab(s string) string {
	out := []rune{}
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				out = append(out, '-')
			}
			out = append(out, r-'A'+'a')
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

func plural(s string) string { return Plural(s) }

// Plural names a resource collection (Contact -> Contacts,
// DeliveryLog -> DeliveryLogs, Key -> Keys). Shared with the EE
// decorator emitter so scoped method names match OSS method names by
// construction.
func Plural(s string) string {
	if len(s) > 1 && strings.HasSuffix(s, "y") && !isVowel(s[len(s)-2]) {
		return s[:len(s)-1] + "ies"
	}
	return s + "s"
}

func orderBy(d metadata.ResourceDefinition) string { return OrderBy(d) }

// OrderBy is the deterministic list ordering for a resource: name
// when present, else newest-first. Shared with the EE decorator
// emitter so scoped reads order identically to OSS reads.
func OrderBy(d metadata.ResourceDefinition) string {
	for _, k := range []string{"name", "created_at"} {
		if _, ok := d.Fields[k]; ok || k == "created_at" {
			if k == "name" {
				if _, ok := d.Fields["name"]; ok {
					return "name"
				}
			}
			return "created_at DESC"
		}
	}
	return "created_at DESC"
}

// isPaginated reports whether List takes a limit: resources with
// status/count fields (jobs, logs) paginate; catalogs list all.
func isPaginated(d metadata.ResourceDefinition) bool {
	for k := range d.Fields {
		if k == "status" || k == "total_count" {
			return true
		}
	}
	return false
}
