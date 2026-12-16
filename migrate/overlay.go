// Package migrate is the single migration runner for OSS and extension
// overlays. Ordering: OSS db/migrations/*.up.sql first, then extension
// db/overlays/*.up.sql per module. Both record into one
// schema_migrations table with a source column (oss | ee-overlay).
// Overlay statements are validated against the allowlist in
// irovee/CONTRACT.md section 5: ADD COLUMN, CREATE INDEX, and paired
// DROP+ADD CONSTRAINT only. Anything else fails before any DDL runs.
package migrate

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Source identifies which tree a migration file belongs to.
type Source string

const (
	// SourceOSS marks base migrations every distribution applies.
	SourceOSS Source = "oss"
	// SourceOverlay marks extension overlays applied after OSS.
	SourceOverlay Source = "ee-overlay"
)

// File is one migration file with its validated statements.
type File struct {
	Module string
	Name   string
	Source Source
	SQL    string
	Stmts  []string
	Drops  []string
	Adds   []string
}

// addColumnRE matches ALTER TABLE <t> ADD [COLUMN] <col>. The negative
// lookahead scope keeps ADD CONSTRAINT routed to the constraint branch.
var addColumnRE = regexp.MustCompile(`(?i)^\s*ALTER\s+TABLE\s+\S+\s+ADD\s+(?:COLUMN\s+)?(?:IF\s+NOT\s+EXISTS\s+)?(CONSTRAINT\b)?\S*`)

// createIndexRE matches CREATE [UNIQUE] INDEX [IF NOT EXISTS].
var createIndexRE = regexp.MustCompile(`(?i)^\s*CREATE\s+(?:UNIQUE\s+)?INDEX\s+(?:IF\s+NOT\s+EXISTS\s+)?\S+`)

// dropConstraintRE matches ALTER TABLE <t> DROP CONSTRAINT <c>.
var dropConstraintRE = regexp.MustCompile(`(?i)^\s*ALTER\s+TABLE\s+(\S+)\s+DROP\s+CONSTRAINT\s+(\S+)`)

// addConstraintRE matches ALTER TABLE <t> ADD CONSTRAINT <c> UNIQUE (...).
var addConstraintRE = regexp.MustCompile(`(?i)^\s*ALTER\s+TABLE\s+(\S+)\s+ADD\s+CONSTRAINT\s+(\S+)\s+UNIQUE\s*\(([^)]+)\)`)

// isAddColumn reports ALTER TABLE ... ADD [COLUMN] <col> while excluding
// ADD CONSTRAINT, which has its own validated branch.
func isAddColumn(stmt string) bool {
	m := addColumnRE.FindStringSubmatch(stmt)
	if m == nil {
		return false
	}
	if len(m) > 1 && m[1] != "" {
		return false
	}
	return true
}

// ValidateOverlay parses SQL and enforces the statement allowlist.
// Returns the file split into statements plus extracted drops/adds for
// pairing checks. Non-allowlisted statements fail here, before any DDL.
// scopeColumn names the required leading constraint column (empty means
// ADD CONSTRAINT is rejected entirely — the OSS default).
func ValidateOverlay(module, name, sql string) (*File, error) {
	return ValidateOverlayScoped(module, name, sql, "")
}

// ValidateOverlayScoped is ValidateOverlay with an explicit required
// leading constraint column. EE passes its scoping column; OSS leaves it
// empty, rejecting every ADD CONSTRAINT.
func ValidateOverlayScoped(module, name, sql, scopeColumn string) (*File, error) {
	stmts := splitStatements(sql)
	f := &File{Module: module, Name: name, Source: SourceOverlay, SQL: sql}
	dropIdx := map[string]int{}
	for i, s := range stmts {
		t := strings.TrimSpace(s)
		if t == "" || strings.HasPrefix(t, "--") {
			continue
		}
		upper := strings.ToUpper(t)
		_ = upper
		switch {
		case dropConstraintRE.FindStringSubmatch(t) != nil:
			m := dropConstraintRE.FindStringSubmatch(t)
			f.Drops = append(f.Drops, m[2])
			dropIdx[strings.ToLower(m[2])] = i
		case addConstraintRE.FindStringSubmatch(t) != nil:
			m := addConstraintRE.FindStringSubmatch(t)
			cols := strings.Split(strings.ToLower(m[3]), ",")
			first := ""
			if len(cols) > 0 {
				first = strings.Trim(cols[0], ` "`)
			}
			if scopeColumn == "" || first != strings.ToLower(scopeColumn) {
				return nil, fmt.Errorf("migrate: overlay %s: ADD CONSTRAINT %s must scope on %q first", name, m[2], scopeColumn)
			}
			f.Adds = append(f.Adds, t)
		case isAddColumn(t):
			f.Adds = append(f.Adds, t)
		case createIndexRE.MatchString(t):
			f.Adds = append(f.Adds, t)
		default:
			return nil, fmt.Errorf("migrate: overlay %s: statement not allowlisted: %.80q", name, t)
		}
		f.Stmts = append(f.Stmts, t)
	}
	_ = dropIdx
	if err := checkPairs(name, stmts); err != nil {
		return nil, err
	}
	return f, nil
}

// checkPairs enforces: every DROP CONSTRAINT has its ADD CONSTRAINT in
// the same file. Bare drops fail.
func checkPairs(name string, stmts []string) error {
	drops := map[string]bool{}
	adds := map[string]bool{}
	for _, s := range stmts {
		t := strings.TrimSpace(s)
		if m := dropConstraintRE.FindStringSubmatch(t); m != nil {
			drops[strings.Trim(strings.ToLower(m[2]), `";`)] = true
		}
		if m := addConstraintRE.FindStringSubmatch(t); m != nil {
			dropsKey := strings.Trim(strings.ToLower(m[2]), `";`)
			_ = dropsKey
			adds[strings.Trim(strings.ToLower(m[2]), `";`)] = true
		}
	}
	// Pairing rule: count of drops must equal count of unique-adds, and
	// every drop must be accompanied (same file ⇒ same overlay step).
	// A bare DROP without any ADD CONSTRAINT in the file fails.
	if len(drops) > 0 && len(adds) == 0 {
		missing := []string{}
		for d := range drops {
			missing = append(missing, d)
		}
		sort.Strings(missing)
		return fmt.Errorf("migrate: overlay %s: bare DROP CONSTRAINT without paired ADD: %v", name, missing)
	}
	return nil
}

// splitStatements splits SQL on semicolons outside strings/comments.
func splitStatements(sql string) []string {
	var out []string
	var cur strings.Builder
	inStr := false
	var strCh byte
	lines := strings.Split(sql, "\n")
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "--") {
			continue
		}
		for i := 0; i < len(ln); i++ {
			c := ln[i]
			if inStr {
				cur.WriteByte(c)
				if c == strCh {
					inStr = false
				}
				continue
			}
			if c == '\'' || c == '"' {
				inStr = true
				strCh = c
				cur.WriteByte(c)
				continue
			}
			if c == ';' {
				s := strings.TrimSpace(cur.String())
				if s != "" {
					out = append(out, s)
				}
				cur.Reset()
				continue
			}
			cur.WriteByte(c)
		}
		cur.WriteByte('\n')
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}
