package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/moduleops"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type settingRow struct {
	ID        string
	ScopeType string
	ScopeID   string
	ValueJSON []byte
	SecretRef *string
	Version   int64
	Active    bool
}

func (store *Store) ListValues(ctx context.Context, module, key string, subject moduleops.SettingSubject) ([]moduleops.ScopedSettingValue, error) {
	if strings.TrimSpace(module) != store.module {
		return nil, fmt.Errorf("settings module %q does not match store module %q", module, store.module)
	}
	if err := validateStableKey("setting key", key); err != nil {
		return nil, err
	}
	scopes := trustedSettingScopes(subject)
	if len(scopes) == 0 {
		return []moduleops.ScopedSettingValue{}, nil
	}
	rows := make([]settingRow, 0, len(scopes))
	query := store.dbFor(ctx).Table("module_settings").
		Select("scope_type, scope_id, value_json, secret_ref, version").
		Where("module_name = ? AND setting_key = ? AND active = true", store.module, key)
	conditions := make([]string, 0, len(scopes))
	arguments := make([]any, 0, len(scopes)*2)
	for scope, scopeID := range scopes {
		conditions = append(conditions, "(scope_type = ? AND scope_id = ?)")
		arguments = append(arguments, scope, scopeID)
	}
	if err := query.Where("("+strings.Join(conditions, " OR ")+")", arguments...).Order("scope_type, scope_id").Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("list module settings: %w", err)
	}
	values := make([]moduleops.ScopedSettingValue, 0, len(rows))
	for _, row := range rows {
		value := moduleops.ScopedSettingValue{Scope: moduleops.SettingScope(row.ScopeType), ScopeID: row.ScopeID, Version: row.Version}
		if row.SecretRef != nil {
			value.SecretRef = *row.SecretRef
		} else {
			value.Value = append(json.RawMessage(nil), row.ValueJSON...)
		}
		values = append(values, value)
	}
	return values, nil
}

func (store *Store) UpsertValue(ctx context.Context, module, key string, value moduleops.ScopedSettingValue, expectedVersion int64, actor string) (moduleops.ScopedSettingValue, error) {
	if strings.TrimSpace(module) != store.module {
		return moduleops.ScopedSettingValue{}, fmt.Errorf("settings module %q does not match store module %q", module, store.module)
	}
	if err := validateSettingWrite(key, value); err != nil {
		return moduleops.ScopedSettingValue{}, err
	}
	actor = strings.TrimSpace(actor)
	var result moduleops.ScopedSettingValue
	err := store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		var current settingRow
		err := tx.Table("module_settings").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("module_name = ? AND setting_key = ? AND scope_type = ? AND scope_id = ?", store.module, key, value.Scope, value.ScopeID).
			Take(&current).Error
		now := store.now().UTC()
		valueJSON, secretRef := nullableSettingValue(value)
		switch {
		case err == nil:
			if current.Active && current.Version != expectedVersion {
				return fmt.Errorf("%w: setting %q expected version %d, current version %d", moduleops.ErrSettingVersionConflict, key, expectedVersion, current.Version)
			}
			if !current.Active && expectedVersion != 0 {
				return fmt.Errorf("%w: setting %q expected version %d, current active version 0", moduleops.ErrSettingVersionConflict, key, expectedVersion)
			}
			current.Version++
			if updateErr := tx.Table("module_settings").Where("id = ?", current.ID).Updates(map[string]any{
				"value_json": valueJSON, "secret_ref": secretRef, "version": current.Version,
				"active": true, "updated_at": now, "updated_by": actor,
			}).Error; updateErr != nil {
				return fmt.Errorf("update module setting: %w", updateErr)
			}
		case errors.Is(err, gorm.ErrRecordNotFound):
			if expectedVersion != 0 {
				return fmt.Errorf("%w: setting %q expected version %d, current version 0", moduleops.ErrSettingVersionConflict, key, expectedVersion)
			}
			current = settingRow{ID: uuid.Must(uuid.NewV7()).String(), Version: 1}
			if createErr := tx.Exec(`
				INSERT INTO module_settings (
					id, module_name, setting_key, scope_type, scope_id, value_json, secret_ref,
					version, active, created_at, updated_at, created_by, updated_by
				) VALUES (?, ?, ?, ?, ?, ?::jsonb, ?, ?, true, ?, ?, ?, ?)`,
				current.ID, store.module, key, value.Scope, value.ScopeID, valueJSON, secretRef,
				current.Version, now, now, actor, actor,
			).Error; createErr != nil {
				return fmt.Errorf("create module setting: %w", createErr)
			}
		default:
			return fmt.Errorf("load module setting: %w", err)
		}
		if err := tx.Exec(`
			INSERT INTO module_setting_versions (
				id, setting_id, version, value_json, secret_ref, active, created_at, created_by
			) VALUES (?, ?, ?, ?::jsonb, ?, true, ?, ?)`,
			uuid.Must(uuid.NewV7()).String(), current.ID, current.Version, valueJSON, secretRef, now, actor,
		).Error; err != nil {
			return fmt.Errorf("record module setting version: %w", err)
		}
		result = value
		result.Version = current.Version
		return nil
	})
	return result, err
}

func (store *Store) DeactivateValue(ctx context.Context, module, key string, scope moduleops.SettingScope, scopeID string, expectedVersion int64, actor string) error {
	if strings.TrimSpace(module) != store.module {
		return fmt.Errorf("settings module %q does not match store module %q", module, store.module)
	}
	if err := validateSettingIdentity(key, scope, scopeID); err != nil {
		return err
	}
	return store.withTx(ctx, func(_ context.Context, tx *gorm.DB) error {
		var current settingRow
		err := tx.Table("module_settings").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("module_name = ? AND setting_key = ? AND scope_type = ? AND scope_id = ?", store.module, key, scope, scopeID).
			Take(&current).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if expectedVersion != 0 {
				return fmt.Errorf("%w: setting %q expected version %d, current version 0", moduleops.ErrSettingVersionConflict, key, expectedVersion)
			}
			return nil
		}
		if err != nil {
			return fmt.Errorf("load module setting: %w", err)
		}
		if !current.Active {
			if expectedVersion != 0 {
				return fmt.Errorf("%w: setting %q expected version %d, current active version 0", moduleops.ErrSettingVersionConflict, key, expectedVersion)
			}
			return nil
		}
		if current.Version != expectedVersion {
			return fmt.Errorf("%w: setting %q expected version %d, current version %d", moduleops.ErrSettingVersionConflict, key, expectedVersion, current.Version)
		}
		current.Version++
		now := store.now().UTC()
		if err := tx.Table("module_settings").Where("id = ?", current.ID).Updates(map[string]any{
			"version": current.Version, "active": false, "updated_at": now, "updated_by": strings.TrimSpace(actor),
		}).Error; err != nil {
			return fmt.Errorf("deactivate module setting: %w", err)
		}
		if err := tx.Exec(`
			INSERT INTO module_setting_versions (
				id, setting_id, version, value_json, secret_ref, active, created_at, created_by
			) VALUES (?, ?, ?, ?::jsonb, ?, false, ?, ?)`,
			uuid.Must(uuid.NewV7()).String(), current.ID, current.Version, nullableJSON(current.ValueJSON),
			current.SecretRef, now, strings.TrimSpace(actor),
		).Error; err != nil {
			return fmt.Errorf("record deactivated module setting version: %w", err)
		}
		return nil
	})
}

func (store *Store) WithinSettingsTransaction(ctx context.Context, operation func(context.Context) error) error {
	if operation == nil {
		return fmt.Errorf("settings transaction operation is required")
	}
	return store.withTx(ctx, func(txContext context.Context, _ *gorm.DB) error {
		return operation(txContext)
	})
}

func trustedSettingScopes(subject moduleops.SettingSubject) map[moduleops.SettingScope]string {
	result := map[moduleops.SettingScope]string{}
	if value := strings.TrimSpace(subject.AppID); value != "" {
		result[moduleops.SettingScopeApp] = value
	}
	if value := strings.TrimSpace(subject.TenantID); value != "" {
		result[moduleops.SettingScopeTenant] = value
	}
	if value := strings.TrimSpace(subject.UserID); value != "" {
		result[moduleops.SettingScopeUser] = value
	}
	return result
}

func validateSettingWrite(key string, value moduleops.ScopedSettingValue) error {
	if err := validateSettingIdentity(key, value.Scope, value.ScopeID); err != nil {
		return err
	}
	inline := len(value.Value) > 0
	secret := strings.TrimSpace(value.SecretRef) != ""
	if inline == secret {
		return fmt.Errorf("module setting requires exactly one inline value or secret reference")
	}
	if inline && !json.Valid(value.Value) {
		return fmt.Errorf("module setting value must be valid JSON")
	}
	return nil
}

func validateSettingIdentity(key string, scope moduleops.SettingScope, scopeID string) error {
	if err := validateStableKey("setting key", key); err != nil {
		return err
	}
	switch scope {
	case moduleops.SettingScopeApp, moduleops.SettingScopeTenant, moduleops.SettingScopeUser:
	default:
		return fmt.Errorf("invalid setting scope %q", scope)
	}
	if strings.TrimSpace(scopeID) == "" {
		return fmt.Errorf("setting scope ID is required")
	}
	return nil
}

func nullableSettingValue(value moduleops.ScopedSettingValue) (any, any) {
	if strings.TrimSpace(value.SecretRef) != "" {
		return nil, strings.TrimSpace(value.SecretRef)
	}
	return string(value.Value), nil
}

func nullableJSON(value []byte) any {
	if len(value) == 0 {
		return nil
	}
	return string(value)
}

func validateStableKey(label, value string) error {
	if err := moduleops.ValidateModuleKey(strings.TrimSpace(value)); err != nil {
		return fmt.Errorf("%s: %w", label, err)
	}
	return nil
}
