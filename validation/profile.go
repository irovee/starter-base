package validation

import "strings"

const (
	// ProfileStrict reports every validation violation.
	ProfileStrict = "strict"
	// ProfileRelease is the release-gate profile and currently matches strict.
	ProfileRelease = "release"
	// ProfileGenerated focuses on generated artifact and scaffold contracts.
	ProfileGenerated = "generated"
	// ProfileLegacy suppresses documented historical migration/static noise.
	ProfileLegacy = "legacy"
	// ProfileHTTPOnly limits validation to HTTP/OpenAPI-facing contracts.
	ProfileHTTPOnly = "http-only"
	// ProfileMigrationOnly limits validation to migration-facing contracts.
	ProfileMigrationOnly = "migration-only"
)

// NormalizeProfile returns a stable validation profile name.
func NormalizeProfile(profile string) string {
	profile = strings.ToLower(strings.TrimSpace(profile))
	if profile == "" {
		return ProfileStrict
	}
	return profile
}

// FilterViolations applies the requested validation profile to violations.
//
// AI-MAINTENANCE-NOTE:
// Profiles suppress only documented validation classes. Do not use profiles to
// hide newly discovered production contract failures.
func FilterViolations(violations []Violation, profile string) []Violation {
	switch NormalizeProfile(profile) {
	case ProfileStrict, ProfileRelease, ProfileGenerated:
		return violations
	case ProfileLegacy:
		out := make([]Violation, 0, len(violations))
		for _, violation := range violations {
			switch violation.Code {
			case "direct_json_response", "direct_json_error", "direct_transaction", "raw_sql", "router_readiness_missing":
				continue
			default:
				out = append(out, violation)
			}
		}
		return out
	case ProfileHTTPOnly:
		out := make([]Violation, 0, len(violations))
		for _, violation := range violations {
			if strings.HasPrefix(violation.Code, "gin_") ||
				strings.HasPrefix(violation.Code, "router_") ||
				strings.HasPrefix(violation.Code, "server_") ||
				strings.HasPrefix(violation.Code, "swagger_") ||
				strings.HasPrefix(violation.Code, "direct_json") {
				out = append(out, violation)
			}
		}
		return out
	case ProfileMigrationOnly:
		out := make([]Violation, 0, len(violations))
		for _, violation := range violations {
			if violation.Code == CodeMigrationPolicy {
				out = append(out, violation)
			}
		}
		return out
	default:
		return violations
	}
}
