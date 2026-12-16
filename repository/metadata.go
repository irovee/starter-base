package repository

import "github.com/irovee/starter-base/basemetadata"

// TenantConfigFromDefinition converts resource metadata into repository tenant
// scoping config.
func TenantConfigFromDefinition(def basemetadata.ResourceDefinition) TenantConfig {
	if def.Tenant == nil {
		return TenantConfig{}
	}
	return TenantConfig{
		Enabled:     def.Tenant.Enabled,
		Column:      def.Tenant.Column,
		Required:    def.Tenant.Required,
		AllowGlobal: def.Tenant.AllowGlobal,
	}
}

// SoftDeleteConfigFromDefinition converts resource metadata into repository
// soft-delete scoping config.
func SoftDeleteConfigFromDefinition(def basemetadata.ResourceDefinition) SoftDeleteConfig {
	if def.SoftDelete == nil {
		return SoftDeleteConfig{}
	}
	return SoftDeleteConfig{
		Enabled:      def.SoftDelete.Enabled,
		Column:       def.SoftDelete.Column,
		Mode:         SoftDeleteMode(def.SoftDelete.Mode),
		IncludeParam: def.SoftDelete.IncludeParam,
	}
}
