package baseconfig

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Source abstracts a configuration value provider.
//
// Architecture role:
//   - Lets production code read environment variables while tests and release
//     validators use deterministic maps.
//   - Keeps config loading independent from process-global state when desired.
type Source interface {
	Lookup(key string) (string, bool)
}

// EnvSource reads configuration values from the process environment.
type EnvSource struct{}

// Lookup returns the raw environment value for key.
func (EnvSource) Lookup(key string) (string, bool) {
	return os.LookupEnv(key)
}

// MapSource is an in-memory Source for tests and deterministic validation.
type MapSource map[string]string

// Lookup returns the configured map value for key.
func (s MapSource) Lookup(key string) (string, bool) {
	value, ok := s[key]
	return value, ok
}

// Field declares one configuration key and its parsing contract.
//
// SECURITY-CONTRACT:
// Sensitive values should be marked Sensitive so reports can expose redacted
// values without leaking credentials. InsecureDefault is rejected in production
// profiles to prevent local-development defaults from reaching deployments.
type Field struct {
	Key             string
	Required        bool
	Default         string
	InsecureDefault bool
	Sensitive       bool
	Parse           func(string) (any, error)
}

// Value is one loaded configuration value in a validation report.
type Value struct {
	Key       string `json:"key"`
	Value     any    `json:"value"`
	Redacted  any    `json:"redacted"`
	Sensitive bool   `json:"sensitive"`
}

// Report contains loaded configuration values and validation errors.
//
// Extension:
//   - CI and bootstrap code should inspect Err instead of panicking inside
//     package-level init functions.
type Report struct {
	Values []Value  `json:"values"`
	Errors []string `json:"errors"`
}

// Err returns a combined validation error when the report contains failures.
func (r Report) Err() error {
	if len(r.Errors) == 0 {
		return nil
	}
	return fmt.Errorf("config validation failed: %s", strings.Join(r.Errors, "; "))
}

// Profile controls environment-specific configuration validation rules.
type Profile string

const (
	// ProfileProduction rejects insecure defaults and is the default Load mode.
	ProfileProduction Profile = "prod"
	// ProfileDevelopment permits local-development defaults.
	ProfileDevelopment Profile = "dev"
	// ProfileTest permits deterministic test defaults.
	ProfileTest Profile = "test"
)

// Load reads fields from source using production validation rules.
func Load(source Source, fields []Field) Report {
	return LoadWithProfile(source, ProfileProduction, fields)
}

// LoadWithProfile reads fields from source and applies profile-specific rules.
//
// AI-MAINTENANCE-NOTE:
// Keep config parsing strict and key-specific. Do not add fallback key guessing
// or alternate environment names without documenting the deployment contract.
func LoadWithProfile(source Source, profile Profile, fields []Field) Report {
	if source == nil {
		source = EnvSource{}
	}
	report := Report{}
	seen := map[string]struct{}{}
	for _, field := range fields {
		key := strings.TrimSpace(field.Key)
		if key == "" {
			report.Errors = append(report.Errors, "config key is required")
			continue
		}
		if _, ok := seen[key]; ok {
			report.Errors = append(report.Errors, key+" is duplicated")
			continue
		}
		seen[key] = struct{}{}
		raw, ok := source.Lookup(key)
		raw = strings.TrimSpace(raw)
		if !ok || raw == "" {
			if profile == ProfileProduction && field.InsecureDefault && field.Default != "" {
				report.Errors = append(report.Errors, key+" insecure default is not allowed in production")
				continue
			}
			raw = field.Default
		}
		if raw == "" && field.Required {
			report.Errors = append(report.Errors, key+" is required")
			continue
		}
		value := any(raw)
		if field.Parse != nil && raw != "" {
			parsed, err := field.Parse(raw)
			if err != nil {
				report.Errors = append(report.Errors, key+": "+err.Error())
				continue
			}
			value = parsed
		}
		redacted := value
		if field.Sensitive {
			redacted = "****"
		}
		report.Values = append(report.Values, Value{Key: key, Value: value, Redacted: redacted, Sensitive: field.Sensitive})
	}
	return report
}

// ParseBool parses a bool configuration value.
func ParseBool(raw string) (any, error) {
	return strconv.ParseBool(raw)
}

// ParseInt parses an integer configuration value.
func ParseInt(raw string) (any, error) {
	return strconv.Atoi(raw)
}

// ParseDuration parses a Go duration configuration value.
func ParseDuration(raw string) (any, error) {
	return time.ParseDuration(raw)
}
