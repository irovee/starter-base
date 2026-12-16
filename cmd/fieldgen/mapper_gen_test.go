package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedMapperNormalizesParsedTimesToUTC(t *testing.T) {
	dir := t.TempDir()
	fields := []fieldInfo{{
		Name:        "EffectiveAt",
		Column:      "effective_at",
		API:         "effective_at",
		GoType:      "time.Time",
		InputCreate: true,
		InputUpdate: true,
	}}
	if err := writeMapperFile(dir, "taxfiling", "TaxFiling", "example/internal/api/httpapi/dto", "example", fields, tenantInfo{}, "", eavInfo{}); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(filepath.Join(dir, "mapper.gen.go"))
	if err != nil {
		t.Fatal(err)
	}
	generated := string(contents)
	for _, required := range []string{"parsed = parsed.UTC()", "return parsed.UTC()"} {
		if !strings.Contains(generated, required) {
			t.Fatalf("generated mapper is missing %q", required)
		}
	}
}
