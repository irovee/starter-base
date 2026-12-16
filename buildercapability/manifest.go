// Package buildercapability defines the provider-neutral contract used by
// modules that expose stable capabilities to the universal application builder.
package buildercapability

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	keyPattern        = regexp.MustCompile(`^[a-z][a-z0-9_]*(?:\.[a-z][a-z0-9_]*)+$`)
	versionPattern    = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+(?:[-+][A-Za-z0-9.-]+)?$`)
	permissionPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*\.[a-z][a-z0-9_]*$`)
)

// Provider is optional. A base.Module implements it only when it intentionally
// publishes capabilities to the application builder.
type Provider interface {
	BuilderCapabilities() []Manifest
}

type Manifest struct {
	Key           string              `json:"key"`
	Version       string              `json:"version"`
	SchemaVersion string              `json:"schema_version,omitempty"`
	DisplayName   string              `json:"display_name"`
	Description   string              `json:"description,omitempty"`
	Visibility    string              `json:"visibility,omitempty"`
	Runtime       Runtime             `json:"runtime,omitempty"`
	Package       *Package            `json:"package,omitempty"`
	Exportable    bool                `json:"exportable"`
	Dependencies  []Dependency        `json:"dependencies,omitempty"`
	Conflicts     []string            `json:"conflicts,omitempty"`
	Resources     []Resource          `json:"resources,omitempty"`
	Actions       []Action            `json:"actions,omitempty"`
	Workflows     []Workflow          `json:"workflows,omitempty"`
	Events        []Event             `json:"events,omitempty"`
	Permissions   []Permission        `json:"permissions,omitempty"`
	Routes        []Route             `json:"routes,omitempty"`
	Blocks        []Block             `json:"blocks,omitempty"`
	Configuration []Configuration     `json:"configuration,omitempty"`
	Export        *PortableProjection `json:"export,omitempty"`
}

// Runtime declares where extension-owned behavior executes. Declarative
// capabilities remain the default and require no untrusted runtime.
type Runtime struct {
	Kind           string   `json:"kind,omitempty"`
	ABIVersion     string   `json:"abi_version,omitempty"`
	Entrypoint     string   `json:"entrypoint,omitempty"`
	ExternalURL    string   `json:"external_url,omitempty"`
	AllowedHosts   []string `json:"allowed_hosts,omitempty"`
	TimeoutMS      int      `json:"timeout_ms,omitempty"`
	MemoryLimitMB  int      `json:"memory_limit_mb,omitempty"`
	MaxConcurrency int      `json:"max_concurrency,omitempty"`
	IsolatedUIPath string   `json:"isolated_ui_path,omitempty"`
	RequiresReview bool     `json:"requires_review,omitempty"`
}

// Package identifies the immutable archive from which a published extension
// release was reviewed. Storage references are server-owned and never accepted
// as trusted publisher declarations.
type Package struct {
	Checksum string   `json:"checksum"`
	Files    []string `json:"files"`
}

type Dependency struct {
	Key     string `json:"key"`
	Version string `json:"version"`
}

type Resource struct {
	Key                string              `json:"key"`
	Table              string              `json:"table"`
	Fields             map[string]Field    `json:"fields"`
	Operations         []string            `json:"operations,omitempty"`
	OperationContracts []ResourceOperation `json:"operation_contracts,omitempty"`
}

// ResourceOperation is the exact, versioned service boundary that generic
// builder runtimes may invoke. It prevents adapters from guessing CRUD paths or
// response envelopes from a resource/table name.
type ResourceOperation struct {
	Operation            string `json:"operation"`
	Method               string `json:"method"`
	Path                 string `json:"path"`
	Permission           string `json:"permission,omitempty"`
	RequestSchemaDigest  string `json:"request_schema_digest,omitempty"`
	ResponseSchemaDigest string `json:"response_schema_digest,omitempty"`
	IdempotencyRequired  bool   `json:"idempotency_required,omitempty"`
	Exportable           bool   `json:"exportable,omitempty"`
}

type Field struct {
	Type      string `json:"type"`
	Required  bool   `json:"required,omitempty"`
	Unique    bool   `json:"unique,omitempty"`
	Reference string `json:"reference,omitempty"`
}

type Action struct {
	Key        string `json:"key"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Permission string `json:"permission,omitempty"`
	Workflow   string `json:"workflow,omitempty"`
}

type Workflow struct {
	Key     string   `json:"key"`
	Version string   `json:"version"`
	Steps   []string `json:"steps"`
}

type Event struct {
	Key       string `json:"key"`
	Direction string `json:"direction"`
}

type Permission struct {
	Key         string `json:"key"`
	Description string `json:"description,omitempty"`
}

type Route struct {
	Key        string `json:"key"`
	Path       string `json:"path"`
	Surface    string `json:"surface"`
	Permission string `json:"permission,omitempty"`
	Template   string `json:"template"`
}

type Block struct {
	Key             string `json:"key"`
	ConfigSchemaRef string `json:"config_schema_ref"`
	RendererRef     string `json:"renderer_ref"`
}

type Configuration struct {
	Key       string `json:"key"`
	Type      string `json:"type"`
	Required  bool   `json:"required,omitempty"`
	Secret    bool   `json:"secret,omitempty"`
	ExportEnv string `json:"export_env,omitempty"`
}

// PortableProjection is declarative compiler input. It must never contain or
// point at the publishing module's repository or source tree.
type PortableProjection struct {
	Version        string         `json:"version"`
	BackendProfile string         `json:"backend_profile"`
	WebProfile     string         `json:"web_profile"`
	MobileProfile  *MobileProfile `json:"mobile_profile,omitempty"`
	Resources      []string       `json:"resources,omitempty"`
	Workflows      []string       `json:"workflows,omitempty"`
	Routes         []string       `json:"routes,omitempty"`
}

// MobileProfile declares native Flutter surfaces that may be selected by the
// Site mobile compiler. It is configuration for code already shipped in the
// application; it must not contain executable source or arbitrary URLs.
type MobileProfile struct {
	Profile        string             `json:"profile"`
	MinimumRuntime string             `json:"minimum_runtime"`
	Screens        []MobileScreen     `json:"screens,omitempty"`
	Workflows      []string           `json:"workflows,omitempty"`
	APIBindings    []MobileAPIBinding `json:"api_bindings,omitempty"`
	DeepLinks      []MobileDeepLink   `json:"deep_links,omitempty"`
}

type MobileScreen struct {
	Key           string `json:"key"`
	Route         string `json:"route"`
	Template      string `json:"template"`
	Permission    string `json:"permission,omitempty"`
	OfflinePolicy string `json:"offline_policy,omitempty"`
}

type MobileAPIBinding struct {
	Key        string `json:"key"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Permission string `json:"permission,omitempty"`
}

type MobileDeepLink struct {
	Pattern string `json:"pattern"`
	Route   string `json:"route"`
}

func ValidateManifest(manifest Manifest) error {
	manifest.Key = strings.TrimSpace(manifest.Key)
	if !keyPattern.MatchString(manifest.Key) {
		return fmt.Errorf("capability key %q must be a dotted lowercase identifier", manifest.Key)
	}
	if !versionPattern.MatchString(strings.TrimSpace(manifest.Version)) {
		return fmt.Errorf("capability %s version %q must be semantic", manifest.Key, manifest.Version)
	}
	if strings.TrimSpace(manifest.DisplayName) == "" {
		return fmt.Errorf("capability %s display name is required", manifest.Key)
	}
	if manifest.SchemaVersion != "" && manifest.SchemaVersion != "pebblemonk.extension.v1" {
		return fmt.Errorf("capability %s schema_version %q is unsupported", manifest.Key, manifest.SchemaVersion)
	}
	if manifest.Visibility != "" && manifest.Visibility != "private" && manifest.Visibility != "unlisted" && manifest.Visibility != "public" {
		return fmt.Errorf("capability %s visibility %q is invalid", manifest.Key, manifest.Visibility)
	}
	if err := validateRuntime(manifest); err != nil {
		return err
	}
	if manifest.Exportable {
		if manifest.Export == nil {
			return fmt.Errorf("capability %s is exportable but has no portable projection", manifest.Key)
		}
		if !versionPattern.MatchString(strings.TrimSpace(manifest.Export.Version)) {
			return fmt.Errorf("capability %s portable projection version is required", manifest.Key)
		}
		if strings.TrimSpace(manifest.Export.BackendProfile) == "" || strings.TrimSpace(manifest.Export.WebProfile) == "" {
			return fmt.Errorf("capability %s portable projection profiles are required", manifest.Key)
		}
		if err := validateMobileProfile(manifest); err != nil {
			return err
		}
	} else if manifest.Export != nil {
		return fmt.Errorf("capability %s has a portable projection but is not marked exportable", manifest.Key)
	}

	seen := map[string]string{}
	add := func(kind, key string) error {
		key = strings.TrimSpace(key)
		if key == "" {
			return fmt.Errorf("capability %s has an empty %s key", manifest.Key, kind)
		}
		if previous, ok := seen[key]; ok {
			return fmt.Errorf("capability %s key %s is duplicated by %s and %s", manifest.Key, key, previous, kind)
		}
		seen[key] = kind
		return nil
	}
	for _, item := range manifest.Resources {
		if err := add("resource", item.Key); err != nil {
			return err
		}
		if err := validateResourceOperations(manifest, item); err != nil {
			return err
		}
	}
	for _, item := range manifest.Actions {
		if err := add("action", item.Key); err != nil {
			return err
		}
	}
	for _, item := range manifest.Workflows {
		if err := add("workflow", item.Key); err != nil {
			return err
		}
	}
	for _, item := range manifest.Events {
		if err := add("event", item.Key); err != nil {
			return err
		}
	}
	for _, item := range manifest.Routes {
		if err := add("route", item.Key); err != nil {
			return err
		}
	}
	for _, item := range manifest.Blocks {
		if err := add("block", item.Key); err != nil {
			return err
		}
	}
	for _, permission := range manifest.Permissions {
		if !permissionPattern.MatchString(strings.TrimSpace(permission.Key)) {
			return fmt.Errorf("capability %s permission %q is invalid", manifest.Key, permission.Key)
		}
	}
	for _, dependency := range manifest.Dependencies {
		if !keyPattern.MatchString(strings.TrimSpace(dependency.Key)) || !versionPattern.MatchString(strings.TrimSpace(dependency.Version)) {
			return fmt.Errorf("capability %s has invalid dependency %q@%q", manifest.Key, dependency.Key, dependency.Version)
		}
		if dependency.Key == manifest.Key {
			return fmt.Errorf("capability %s cannot depend on itself", manifest.Key)
		}
	}
	for _, conflict := range manifest.Conflicts {
		if !keyPattern.MatchString(strings.TrimSpace(conflict)) || conflict == manifest.Key {
			return fmt.Errorf("capability %s has invalid conflict %q", manifest.Key, conflict)
		}
	}
	return nil
}

func validateResourceOperations(manifest Manifest, resource Resource) error {
	declaredPermissions := make(map[string]bool, len(manifest.Permissions))
	for _, permission := range manifest.Permissions {
		declaredPermissions[strings.TrimSpace(permission.Key)] = true
	}
	seen := make(map[string]bool, len(resource.OperationContracts))
	for _, contract := range resource.OperationContracts {
		operation := strings.TrimSpace(contract.Operation)
		if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(operation) || seen[operation] {
			return fmt.Errorf("capability %s resource %s has an invalid or duplicate operation %q", manifest.Key, resource.Key, contract.Operation)
		}
		seen[operation] = true
		method := strings.ToUpper(strings.TrimSpace(contract.Method))
		if !map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}[method] {
			return fmt.Errorf("capability %s resource %s operation %s has invalid method %q", manifest.Key, resource.Key, operation, contract.Method)
		}
		path := strings.TrimSpace(contract.Path)
		if !strings.HasPrefix(path, "/") || strings.Contains(path, "?") || strings.Contains(path, "#") || strings.Contains(path, "..") {
			return fmt.Errorf("capability %s resource %s operation %s has invalid path %q", manifest.Key, resource.Key, operation, contract.Path)
		}
		permission := strings.TrimSpace(contract.Permission)
		if permission != "" && (!permissionPattern.MatchString(permission) || !declaredPermissions[permission]) {
			return fmt.Errorf("capability %s resource %s operation %s permission %q is not declared", manifest.Key, resource.Key, operation, contract.Permission)
		}
		for name, digest := range map[string]string{"request": contract.RequestSchemaDigest, "response": contract.ResponseSchemaDigest} {
			digest = strings.TrimSpace(digest)
			if digest == "" {
				continue
			}
			decoded, err := hex.DecodeString(digest)
			if err != nil || len(decoded) != 32 || digest != strings.ToLower(digest) {
				return fmt.Errorf("capability %s resource %s operation %s %s schema digest must be lowercase sha256", manifest.Key, resource.Key, operation, name)
			}
		}
	}
	return nil
}

func validateMobileProfile(manifest Manifest) error {
	profile := manifest.Export.MobileProfile
	if profile == nil {
		return nil
	}
	if profile.Profile != "flutter_v1" && profile.Profile != "flutter_v2" {
		return fmt.Errorf("capability %s mobile profile %q is unsupported", manifest.Key, profile.Profile)
	}
	if !versionPattern.MatchString(strings.TrimSpace(profile.MinimumRuntime)) {
		return fmt.Errorf("capability %s mobile minimum_runtime must be semantic", manifest.Key)
	}
	permissions := map[string]bool{}
	for _, permission := range manifest.Permissions {
		permissions[permission.Key] = true
	}
	workflows := map[string]bool{}
	for _, workflow := range manifest.Workflows {
		workflows[workflow.Key] = true
	}
	for _, key := range profile.Workflows {
		if !workflows[key] {
			return fmt.Errorf("capability %s mobile workflow %q is not declared", manifest.Key, key)
		}
	}
	routes := map[string]bool{}
	keys := map[string]bool{}
	for _, screen := range profile.Screens {
		if strings.TrimSpace(screen.Key) == "" || keys[screen.Key] {
			return fmt.Errorf("capability %s has an empty or duplicate mobile screen key %q", manifest.Key, screen.Key)
		}
		keys[screen.Key] = true
		if !strings.HasPrefix(screen.Route, "/") || routes[screen.Route] {
			return fmt.Errorf("capability %s has an invalid or duplicate mobile route %q", manifest.Key, screen.Route)
		}
		routes[screen.Route] = true
		if strings.TrimSpace(screen.Template) == "" {
			return fmt.Errorf("capability %s mobile screen %s requires a template", manifest.Key, screen.Key)
		}
		if screen.Permission != "" && !permissions[screen.Permission] {
			return fmt.Errorf("capability %s mobile screen permission %q is not declared", manifest.Key, screen.Permission)
		}
		if screen.OfflinePolicy != "" && screen.OfflinePolicy != "online" && screen.OfflinePolicy != "cached_read" {
			return fmt.Errorf("capability %s mobile screen %s has invalid offline policy %q", manifest.Key, screen.Key, screen.OfflinePolicy)
		}
	}
	for _, binding := range profile.APIBindings {
		method := strings.ToUpper(strings.TrimSpace(binding.Method))
		if strings.TrimSpace(binding.Key) == "" || !strings.HasPrefix(binding.Path, "/") || !map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}[method] {
			return fmt.Errorf("capability %s mobile API binding %q is invalid", manifest.Key, binding.Key)
		}
		if binding.Permission != "" && !permissions[binding.Permission] {
			return fmt.Errorf("capability %s mobile API permission %q is not declared", manifest.Key, binding.Permission)
		}
	}
	for _, deepLink := range profile.DeepLinks {
		if !strings.HasPrefix(deepLink.Pattern, "/") || !routes[deepLink.Route] {
			return fmt.Errorf("capability %s mobile deep link %q targets an unknown route", manifest.Key, deepLink.Pattern)
		}
	}
	return nil
}

func validateRuntime(manifest Manifest) error {
	runtime := manifest.Runtime
	kind := strings.TrimSpace(runtime.Kind)
	if kind == "" {
		kind = "declarative"
	}
	switch kind {
	case "declarative":
		if runtime.Entrypoint != "" || runtime.ExternalURL != "" {
			return fmt.Errorf("capability %s declarative runtime cannot declare an executable entrypoint", manifest.Key)
		}
	case "wasm":
		if runtime.ABIVersion == "" || runtime.Entrypoint == "" {
			return fmt.Errorf("capability %s wasm runtime requires abi_version and entrypoint", manifest.Key)
		}
		if runtime.TimeoutMS <= 0 || runtime.TimeoutMS > 30000 || runtime.MemoryLimitMB <= 0 || runtime.MemoryLimitMB > 256 || runtime.MaxConcurrency <= 0 || runtime.MaxConcurrency > 100 {
			return fmt.Errorf("capability %s wasm runtime limits are invalid", manifest.Key)
		}
	case "external":
		if !strings.HasPrefix(runtime.ExternalURL, "https://") {
			return fmt.Errorf("capability %s external runtime requires an https URL", manifest.Key)
		}
	case "hybrid":
		if runtime.ABIVersion == "" || runtime.Entrypoint == "" || !strings.HasPrefix(runtime.ExternalURL, "https://") {
			return fmt.Errorf("capability %s hybrid runtime requires wasm and https external contracts", manifest.Key)
		}
	default:
		return fmt.Errorf("capability %s runtime kind %q is invalid", manifest.Key, runtime.Kind)
	}
	if runtime.IsolatedUIPath != "" && strings.HasPrefix(runtime.IsolatedUIPath, "/") {
		return fmt.Errorf("capability %s isolated UI path must be package-relative", manifest.Key)
	}
	return nil
}

// Sorted returns a deterministic copy suitable for APIs, snapshots, and export
// checksums.
func Sorted(items []Manifest) []Manifest {
	out := append([]Manifest(nil), items...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Key == out[j].Key {
			return out[i].Version < out[j].Version
		}
		return out[i].Key < out[j].Key
	})
	return out
}
