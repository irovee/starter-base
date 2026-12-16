// Package configcontract defines auditable module environment contracts.
package configcontract

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

const ManifestName = "config.env.yaml"

type Manifest struct {
	Module          string   `yaml:"module" json:"module"`
	AllowUnknownEnv bool     `yaml:"allow_unknown_env,omitempty" json:"allow_unknown_env,omitempty"`
	Env             []EnvVar `yaml:"env" json:"env"`
}

type EnvVar struct {
	Name         string   `yaml:"name" json:"name"`
	Kind         string   `yaml:"kind" json:"kind"`
	Required     bool     `yaml:"required" json:"required"`
	Environments []string `yaml:"environments" json:"environments"`
	Default      string   `yaml:"default,omitempty" json:"default,omitempty"`
	Description  string   `yaml:"description" json:"description"`
	Sensitive    bool     `yaml:"sensitive" json:"sensitive"`
	Kubernetes   K8sRef   `yaml:"kubernetes,omitempty" json:"kubernetes,omitempty"`
}

type K8sRef struct {
	Deployment string `yaml:"deployment,omitempty" json:"deployment,omitempty"`
	Secret     string `yaml:"secret,omitempty" json:"secret,omitempty"`
	ConfigMap  string `yaml:"configmap,omitempty" json:"configmap,omitempty"`
	Key        string `yaml:"key,omitempty" json:"key,omitempty"`
	Value      string `yaml:"value,omitempty" json:"value,omitempty"`
}

type Catalog struct {
	Manifests []Manifest `json:"manifests"`
}

type Finding struct {
	Module string `json:"module"`
	Name   string `json:"name,omitempty"`
	Code   string `json:"code"`
	Msg    string `json:"message"`
}

func LoadManifest(path string) (Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, err
	}
	var manifest Manifest
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", path, err)
	}
	return manifest, nil
}

func LoadCatalog(root string, modules []string) (Catalog, error) {
	var paths []string
	if len(modules) > 0 {
		for _, module := range modules {
			if module == "education" {
				paths = append(paths, filepath.Join(root, "modules", "education", ManifestName))
				continue
			}
			paths = append(paths, filepath.Join(root, "modules", module, ManifestName))
		}
	} else {
		matches, err := filepath.Glob(filepath.Join(root, "modules", "*", ManifestName))
		if err != nil {
			return Catalog{}, err
		}
		paths = append(paths, matches...)
	}
	sort.Strings(paths)
	var catalog Catalog
	for _, path := range paths {
		manifest, err := LoadManifest(path)
		if err != nil {
			return Catalog{}, err
		}
		catalog.Manifests = append(catalog.Manifests, manifest)
	}
	return catalog, nil
}

func (c Catalog) Filter(module string, env string) Catalog {
	var out Catalog
	for _, manifest := range c.Manifests {
		if module != "" && manifest.Module != module {
			continue
		}
		next := Manifest{Module: manifest.Module, AllowUnknownEnv: manifest.AllowUnknownEnv}
		for _, item := range manifest.Env {
			if env == "" || item.AppliesTo(env) {
				next.Env = append(next.Env, item)
			}
		}
		if len(next.Env) > 0 || module == "" {
			out.Manifests = append(out.Manifests, next)
		}
	}
	return out
}

func (e EnvVar) AppliesTo(env string) bool {
	if env == "" || len(e.Environments) == 0 {
		return true
	}
	for _, candidate := range e.Environments {
		if strings.EqualFold(strings.TrimSpace(candidate), env) {
			return true
		}
	}
	return false
}

func ValidateManifest(manifest Manifest) []Finding {
	var findings []Finding
	module := strings.TrimSpace(manifest.Module)
	if module == "" {
		findings = append(findings, Finding{Code: "module.required", Msg: "module is required"})
	}
	seen := map[string]struct{}{}
	for _, item := range manifest.Env {
		name := strings.TrimSpace(item.Name)
		if name == "" {
			findings = append(findings, Finding{Module: module, Code: "env.name.required", Msg: "env name is required"})
			continue
		}
		if _, ok := seen[name]; ok {
			findings = append(findings, Finding{Module: module, Name: name, Code: "env.duplicate", Msg: "env name is duplicated"})
		}
		seen[name] = struct{}{}
		switch item.Kind {
		case "secret", "config":
		default:
			findings = append(findings, Finding{Module: module, Name: name, Code: "env.kind.invalid", Msg: "kind must be secret or config"})
		}
		if len(item.Environments) == 0 {
			findings = append(findings, Finding{Module: module, Name: name, Code: "env.environments.required", Msg: "at least one environment is required"})
		}
		if strings.TrimSpace(item.Description) == "" {
			findings = append(findings, Finding{Module: module, Name: name, Code: "env.description.required", Msg: "description is required"})
		}
		if item.Sensitive && item.Default != "" {
			findings = append(findings, Finding{Module: module, Name: name, Code: "env.sensitive.default", Msg: "sensitive env vars must not declare defaults"})
		}
		if item.Kubernetes.Secret != "" && item.Kubernetes.ConfigMap != "" {
			findings = append(findings, Finding{Module: module, Name: name, Code: "env.kubernetes.ref.ambiguous", Msg: "only one of kubernetes.secret or kubernetes.configmap may be set"})
		}
		if item.Kubernetes.Value != "" && (item.Kubernetes.Secret != "" || item.Kubernetes.ConfigMap != "") {
			findings = append(findings, Finding{Module: module, Name: name, Code: "env.kubernetes.ref.ambiguous", Msg: "kubernetes.value cannot be combined with a secret or configmap reference"})
		}
		if (item.Kubernetes.Secret != "" || item.Kubernetes.ConfigMap != "") && item.Kubernetes.Key == "" {
			findings = append(findings, Finding{Module: module, Name: name, Code: "env.kubernetes.key.missing", Msg: "kubernetes key is required when secret/configmap is set"})
		}
	}
	return findings
}

// ValidateManifestCoverage ensures every independently deployable child module
// publishes both its environment contract and a safe local example.
func ValidateManifestCoverage(root string) ([]Finding, error) {
	moduleDirs, err := filepath.Glob(filepath.Join(root, "modules", "*"))
	if err != nil {
		return nil, err
	}
	sort.Strings(moduleDirs)
	var findings []Finding
	for _, moduleDir := range moduleDirs {
		info, err := os.Stat(moduleDir)
		if err != nil || !info.IsDir() {
			continue
		}
		module := filepath.Base(moduleDir)
		if module == "base" {
			continue
		}
		if _, err := os.Stat(filepath.Join(moduleDir, "go.mod")); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if _, err := os.Stat(filepath.Join(moduleDir, ManifestName)); err != nil {
			if !os.IsNotExist(err) {
				return nil, err
			}
			findings = append(findings, Finding{Module: module, Code: "module.config_manifest.missing", Msg: ManifestName + " is required for deployable modules"})
		}
		if _, err := os.Stat(filepath.Join(moduleDir, ".env.example")); err != nil {
			if !os.IsNotExist(err) {
				return nil, err
			}
			findings = append(findings, Finding{Module: module, Code: "module.env_example.missing", Msg: ".env.example is required for deployable modules"})
		}
	}
	return findings, nil
}

func ValidateCatalog(catalog Catalog) []Finding {
	var findings []Finding
	seenModules := map[string]struct{}{}
	for _, manifest := range catalog.Manifests {
		if _, ok := seenModules[manifest.Module]; ok {
			findings = append(findings, Finding{Module: manifest.Module, Code: "module.duplicate", Msg: "module manifest is duplicated"})
		}
		seenModules[manifest.Module] = struct{}{}
		findings = append(findings, ValidateManifest(manifest)...)
	}
	return findings
}

func RedactedDefault(item EnvVar) string {
	if item.Sensitive {
		return ""
	}
	return item.Default
}

func FindingError(findings []Finding) error {
	if len(findings) == 0 {
		return nil
	}
	var b strings.Builder
	for _, finding := range findings {
		if finding.Module != "" {
			b.WriteString(finding.Module)
			b.WriteString(": ")
		}
		if finding.Name != "" {
			b.WriteString(finding.Name)
			b.WriteString(": ")
		}
		b.WriteString(finding.Code)
		b.WriteString(": ")
		b.WriteString(finding.Msg)
		b.WriteByte('\n')
	}
	return errors.New(strings.TrimSpace(b.String()))
}
