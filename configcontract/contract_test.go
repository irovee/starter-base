package configcontract

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadManifestAndValidate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ManifestName)
	if err := os.WriteFile(path, []byte(`
module: auth
env:
  - name: AUTH_DB_DSN
    kind: secret
    required: true
    environments: [dev, sit, prod]
    description: Auth database DSN
    sensitive: true
    kubernetes:
      deployment: pebblemonk-go-auth
      secret: pebblemonk-go-auth-db
      key: dsn
`), 0o644); err != nil {
		t.Fatal(err)
	}
	manifest, err := LoadManifest(path)
	if err != nil {
		t.Fatalf("LoadManifest() error = %v", err)
	}
	if manifest.Module != "auth" || len(manifest.Env) != 1 {
		t.Fatalf("manifest = %+v", manifest)
	}
	if findings := ValidateManifest(manifest); len(findings) != 0 {
		t.Fatalf("ValidateManifest() = %+v", findings)
	}
}

func TestValidateManifestRejectsSensitiveDefault(t *testing.T) {
	findings := ValidateManifest(Manifest{
		Module: "auth",
		Env: []EnvVar{{
			Name:         "AUTH_HMAC_SECRET",
			Kind:         "secret",
			Required:     true,
			Environments: []string{"prod"},
			Default:      "secret",
			Description:  "Signing secret",
			Sensitive:    true,
			Kubernetes:   K8sRef{Secret: "auth-secrets", Key: "hmac_secret"},
		}},
	})
	if len(findings) == 0 || findings[0].Code != "env.sensitive.default" {
		t.Fatalf("findings = %+v", findings)
	}
}

func TestWriteMarkdownRedactsSensitiveDefaults(t *testing.T) {
	var out bytes.Buffer
	err := WriteMarkdown(&out, Catalog{Manifests: []Manifest{{
		Module: "auth",
		Env: []EnvVar{{
			Name:         "AUTH_HMAC_SECRET",
			Kind:         "secret",
			Required:     true,
			Environments: []string{"prod"},
			Default:      "secret",
			Description:  "Signing secret",
			Sensitive:    true,
		}},
	}}}, "prod")
	if err != nil {
		t.Fatalf("WriteMarkdown() error = %v", err)
	}
	if strings.Contains(out.String(), "secret | Signing") {
		t.Fatalf("sensitive default leaked: %s", out.String())
	}
}

func TestValidateK8sFindsMissingAndUnknownEnv(t *testing.T) {
	catalog := Catalog{Manifests: []Manifest{{
		Module: "auth",
		Env: []EnvVar{{
			Name:         "AUTH_DB_DSN",
			Kind:         "secret",
			Required:     true,
			Environments: []string{"sit"},
			Description:  "Auth database DSN",
			Sensitive:    true,
			Kubernetes:   K8sRef{Deployment: "pebblemonk-go-auth", Secret: "pebblemonk-go-auth-db", Key: "dsn"},
		}},
	}}}
	findings := ValidateK8s(catalog, "sit", K8sState{
		Deployments: map[string]DeploymentEnv{
			"pebblemonk-go-auth": {Env: map[string]EnvSource{
				"EXTRA": {Value: true},
			}},
		},
		Secrets: map[string]map[string]struct{}{},
	})
	codes := map[string]bool{}
	for _, finding := range findings {
		codes[finding.Code] = true
	}
	for _, code := range []string{"k8s.env.missing", "k8s.env.unknown", "k8s.secret.missing"} {
		if !codes[code] {
			t.Fatalf("missing finding %s in %+v", code, findings)
		}
	}
}

func TestValidateK8sSkipsEnvWithoutDeploymentRef(t *testing.T) {
	catalog := Catalog{Manifests: []Manifest{{
		Module: "auth",
		Env: []EnvVar{{
			Name:         "AUTH_BOOTSTRAP_ENABLED",
			Kind:         "config",
			Required:     false,
			Environments: []string{"sit"},
			Description:  "Enables guarded bootstrap.",
			Sensitive:    false,
		}},
	}}}
	findings := ValidateK8s(catalog, "sit", K8sState{
		Deployments: map[string]DeploymentEnv{},
		Secrets:     map[string]map[string]struct{}{},
		ConfigMaps:  map[string]map[string]struct{}{},
	})
	if len(findings) != 0 {
		t.Fatalf("ValidateK8s() = %+v", findings)
	}
}

func TestValidateK8sChecksDeclaredLiteralValue(t *testing.T) {
	catalog := Catalog{Manifests: []Manifest{{
		Module: "auth",
		Env: []EnvVar{{
			Name: "AUTH_BRAND_ASSET_STORE", Kind: "config", Required: true,
			Environments: []string{"sit"}, Description: "Asset store provider.",
			Kubernetes: K8sRef{Deployment: "auth", Value: "s3"},
		}},
	}}}
	state := K8sState{Deployments: map[string]DeploymentEnv{
		"auth": {Env: map[string]EnvSource{
			"AUTH_BRAND_ASSET_STORE": {Value: true, Literal: "memory"},
		}},
	}}
	findings := ValidateK8s(catalog, "sit", state)
	if len(findings) != 1 || findings[0].Code != "k8s.env.literal.mismatch" {
		t.Fatalf("ValidateK8s() = %+v", findings)
	}
}

func TestValidateManifestCoverage(t *testing.T) {
	root := t.TempDir()
	for _, module := range []string{"base", "complete", "missing"} {
		dir := filepath.Join(root, "modules", module)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/"+module+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	complete := filepath.Join(root, "modules", "complete")
	if err := os.WriteFile(filepath.Join(complete, ManifestName), []byte("module: complete\nenv: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(complete, ".env.example"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	findings, err := ValidateManifestCoverage(root)
	if err != nil {
		t.Fatalf("ValidateManifestCoverage() error = %v", err)
	}
	if len(findings) != 2 || findings[0].Module != "missing" || findings[1].Module != "missing" {
		t.Fatalf("ValidateManifestCoverage() = %+v", findings)
	}
}
