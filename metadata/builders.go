package metadata

import (
	"fmt"
	"strings"
)

// idField is the standard primary key present on every resource.
func idField() FieldDefinition {
	return FieldDefinition{Name: "ID", JSONName: "id", DBColumn: "id", DataType: UUID, GoType: "string"}
}

// auditFields are the standard timestamp columns on every resource.
func auditFields() map[string]FieldDefinition {
	return map[string]FieldDefinition{
		"created_at": {Name: "CreatedAt", JSONName: "created_at", DBColumn: "created_at", DataType: Datetime, GoType: "time.Time"},
		"updated_at": {Name: "UpdatedAt", JSONName: "updated_at", DBColumn: "updated_at", DataType: Datetime, GoType: "time.Time"},
	}
}

// BaseResource builds the standard tenant-free resource: id + audit
// fields plus the given business fields. Business modules compose this
// helper instead of repeating id/audit metadata.
func BaseResource(name, table string, fields map[string]FieldDefinition) ResourceDefinition {
	merged := map[string]FieldDefinition{"id": idField()}
	for k, v := range fields {
		merged[k] = v
	}
	for k, v := range auditFields() {
		if _, exists := merged[k]; !exists {
			merged[k] = v
		}
	}
	return ResourceDefinition{Name: name, TableName: table, Fields: merged}
}

// Validate enforces OSS invariants: well-formed names, closed types,
// and zero scoping-named fields. Any tenant-named field fails.
func Validate(r ResourceDefinition) error {
	if r.Name == "" || r.TableName == "" {
		return fmt.Errorf("metadata: resource name and table are required")
	}
	for key, f := range r.Fields {
		lower := strings.ToLower(f.DBColumn)
		if lower == "" {
			lower = strings.ToLower(key)
		}
		grandfathered := f.LegacyTenant && lower == "tenant_id"
		if f.LegacyTenant && !grandfathered {
			return fmt.Errorf("metadata: LegacyTenant on %q names no tenant_id column in OSS resource %s (grandfathering covers carried-over tenant_id only)", key, r.Name)
		}
		if f.LegacyTenant && f.DataType != UUID {
			return fmt.Errorf("metadata: grandfathered tenant_id in OSS resource %s must be UUID-typed", r.Name)
		}
		if f.LegacyCarry {
			if lower == "partner_id" {
				return fmt.Errorf("metadata: LegacyCarry on partner_id is forbidden in OSS resource %s (scope columns are EE-owned, no exception path)", r.Name)
			}
			if lower == "tenant_id" {
				return fmt.Errorf("metadata: LegacyCarry on tenant_id is forbidden in OSS resource %s (use LegacyTenantField)", r.Name)
			}
		}
		if !grandfathered && !f.LegacyCarry {
			switch lower {
			case "tenant_id", "tenantid", "org_id", "workspace_id", "customer_id",
				"partner_id", "partnerid", "partner_ref", "reseller_id", "storefront_id":
				return fmt.Errorf("metadata: scoping field %q is forbidden in OSS resource %s", key, r.Name)
			}
			for _, sub := range []string{"partner", "tenant", "reseller", "storefront"} {
				if strings.Contains(lower, sub) {
					return fmt.Errorf("metadata: scoping-named field %q is forbidden in OSS resource %s", key, r.Name)
				}
			}
		}
		switch f.DataType {
		case String, UUID, Long, BigInt, Boolean, Datetime, Text, JSON, Enum, Numeric, Float, Bytes, Vector:
		default:
			return fmt.Errorf("metadata: resource %s field %q has unknown type %q", r.Name, key, f.DataType)
		}
	}
	for i, cols := range r.UniqueTogether {
		if len(cols) < 2 {
			return fmt.Errorf("metadata: resource %s UniqueTogether[%d] needs at least 2 columns (single-column uniqueness uses FieldDefinition.Unique)", r.Name, i)
		}
		seen := map[string]bool{}
		for _, c := range cols {
			cl := strings.ToLower(c)
			if seen[cl] {
				return fmt.Errorf("metadata: resource %s UniqueTogether[%d] repeats column %q", r.Name, i, c)
			}
			seen[cl] = true
			f, ok := r.Fields[cl]
			if !ok {
				// Allow DBColumn spelling as well.
				found := false
				for k, ff := range r.Fields {
					if strings.ToLower(ff.DBColumn) == cl || strings.ToLower(k) == cl {
						f, found = ff, true
						break
					}
				}
				if !found {
					return fmt.Errorf("metadata: resource %s UniqueTogether[%d] references unknown field %q", r.Name, i, c)
				}
			}
			if f.DataType == JSON {
				return fmt.Errorf("metadata: resource %s UniqueTogether[%d] column %q is jsonb: not indexable for uniqueness", r.Name, i, c)
			}
		}
		// Scoping columns are rejected explicitly — composites must be
		// business columns only. Tenant/partner scoping is an EE
		// overlay concern, never an OSS declaration.
		for _, c := range cols {
			lc := strings.ToLower(c)
			switch lc {
			case "tenant_id", "tenantid", "org_id", "workspace_id", "customer_id",
				"partner_id", "partnerid", "partner_ref", "reseller_id", "storefront_id":
				return fmt.Errorf("metadata: resource %s UniqueTogether[%d] must not name scoping column %q", r.Name, i, c)
			}
		}
	}
	return nil
}
