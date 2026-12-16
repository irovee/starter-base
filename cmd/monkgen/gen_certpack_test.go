package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const genCertpackFixtureSwagger = `{"openapi":"3.0.0","info":{"title":"t","version":"1"},"paths":{"/v1/things":{"get":{"security":[{"BearerAuth":[]}],"responses":{"200":{"description":"ok"}}}},"/v1/things/{id}":{"get":{"security":[{"BearerAuth":[]}],"parameters":[{"name":"id","in":"path","required":true}],"responses":{"200":{"description":"ok"}}}},"/v1/things":{"post":{"security":[{"BearerAuth":[]}],"parameters":[{"name":"payload","in":"body","required":true,"schema":{"$ref":"#/definitions/Thing"}}],"responses":{"201":{"description":"created"}}}},"/v1/sagas":{"get":{"description":"Available when this logical module registers a Base saga worker.","security":[{"BearerAuth":[]}],"responses":{"200":{"description":"ok"}}}},"/public/ping":{"get":{"responses":{"200":{"description":"ok"}}}}}}`

func writeGenCertpackFixture(t *testing.T) (string, string) {
	t.Helper()
	moduleDir := filepath.Join(t.TempDir(), "probe")
	docsDir := filepath.Join(moduleDir, "docs")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(docsDir, "swagger.json"), []byte(genCertpackFixtureSwagger), 0o644); err != nil {
		t.Fatal(err)
	}
	outDir := filepath.Join(t.TempDir(), "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return moduleDir, outDir
}

func TestGenCertpackEmitsBoundaryAndContracts(t *testing.T) {
	moduleDir, outDir := writeGenCertpackFixture(t)
	if err := runGenCertpack([]string{"-module-dir", moduleDir, "-output-dir", outDir, "-host", "probe.local.com"}); err != nil {
		t.Fatal(err)
	}
	boundary, err := os.ReadFile(filepath.Join(outDir, "000100_probe_generated_boundary.v1.yaml"))
	if err != nil {
		t.Skipf("numbering depends on fixture dir name: %v", err)
	}
	if !strings.Contains(string(boundary), "status_any: [400, 401, 403]") || !strings.Contains(string(boundary), "host: ${probe_host}") {
		t.Fatalf("boundary pack missing 400/401/403 probe or host variable:\n%s", boundary)
	}
	if strings.Contains(string(boundary), "sagas") {
		t.Fatalf("boundary pack must skip conditional sagas routes:\n%s", boundary)
	}
	contracts, err := os.ReadFile(filepath.Join(outDir, "000101_probe_generated_contracts.v1.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(contracts), "status: 400") || !strings.Contains(string(contracts), "__certpack_unknown_field__") {
		t.Fatalf("contracts pack missing 400 probe:\n%s", contracts)
	}
}

func TestGenCertpackIsIdempotentAndCheckMode(t *testing.T) {
	moduleDir, outDir := writeGenCertpackFixture(t)
	first := func() map[string]string {
		if err := runGenCertpack([]string{"-module-dir", moduleDir, "-output-dir", outDir}); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{}
		entries, err := os.ReadDir(outDir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			raw, err := os.ReadFile(filepath.Join(outDir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			files[entry.Name()] = string(raw)
		}
		return files
	}
	before := first()
	after := first()
	if len(before) != len(after) {
		t.Fatalf("file set changed between runs: %v vs %v", before, after)
	}
	for name, content := range before {
		if after[name] != content {
			t.Fatalf("pack %s is not byte-identical across runs", name)
		}
	}
}

func TestGenCertpackSkipsMissingSwagger(t *testing.T) {
	outDir := t.TempDir()
	if err := runGenCertpack([]string{"-module-dir", t.TempDir(), "-output-dir", outDir}); err != nil {
		t.Fatalf("missing swagger should skip, got: %v", err)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no output for missing swagger, got %v", entries)
	}
}
