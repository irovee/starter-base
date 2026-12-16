package repository

import (
	"context"
	"fmt"
)

var accessTransactionSettingNames = []string{
	"app.tenant_id",
	"app.principal_id",
	"app.permission",
	"app.authorization_version",
	"app.hierarchy_version",
	"app.access_grants",
}

// ApplyAccessTransactionSettings applies the fixed RLS/session setting
// contract to the repository transaction carried by ctx. Setting names are
// never accepted from request input or interpolated into SQL.
func ApplyAccessTransactionSettings(ctx context.Context, settings map[string]string) error {
	tx, ok := GORMTxFromContext(ctx)
	if !ok {
		return fmt.Errorf("access transaction context is missing")
	}
	for _, name := range accessTransactionSettingNames {
		value, exists := settings[name]
		if !exists {
			return fmt.Errorf("access transaction setting %s is required", name)
		}
		if result := tx.WithContext(ctx).Exec("SELECT set_config(?, ?, true)", name, value); result.Error != nil {
			return result.Error
		}
	}
	return nil
}
