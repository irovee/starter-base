// Package hostpolicy owns platform-wide hostname label policy shared by
// provisioning services and browser routing.
package hostpolicy

import "strings"

var reservedCustomerLabels = map[string]struct{}{
	"admin":    {},
	"app":      {},
	"api":      {},
	"assets":   {},
	"auth":     {},
	"cdn":      {},
	"console":  {},
	"dev":      {},
	"edge":     {},
	"mail":     {},
	"main":     {},
	"partners": {},
	"site":     {},
	"sit":      {},
	"staging":  {},
	"status":   {},
	"support":  {},
	"uat":      {},
	"webmail":  {},
	"www":      {},
}

// IsReservedCustomerLabel reports whether a normalized customer slug would
// collide with a platform- or partner-owned hostname surface.
func IsReservedCustomerLabel(value string) bool {
	_, reserved := reservedCustomerLabels[strings.ToLower(strings.TrimSpace(value))]
	return reserved
}

// ReservedCustomerLabels returns a stable copy for validation UIs and tests.
func ReservedCustomerLabels() []string {
	return []string{"admin", "app", "api", "assets", "auth", "cdn", "console", "dev", "edge", "mail", "main", "partners", "site", "sit", "staging", "status", "support", "uat", "webmail", "www"}
}
