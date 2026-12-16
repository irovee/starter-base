package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/swaggerparams"
)

const SettingsPath = "/module-settings"

type Controller struct {
	module  string
	reader  *moduleops.SettingsReader
	manager *moduleops.SettingsManager
}

// SettingsStore is the persistence boundary required by the shared module
// settings HTTP contract. Concrete database adapters are wired by module
// composition roots, never by this HTTP package.
type SettingsStore interface {
	moduleops.SettingsStore
	moduleops.SettingsWriteStore
	moduleops.SettingsTransactionStore
}

type SettingValueResponse struct {
	Value      json.RawMessage        `json:"value,omitempty"`
	Source     string                 `json:"source"`
	Scope      moduleops.SettingScope `json:"scope,omitempty"`
	Version    int64                  `json:"version"`
	Configured bool                   `json:"configured"`
}

type SettingResponse struct {
	Key             string                        `json:"key"`
	Type            moduleops.SettingValueType    `json:"type"`
	AllowedScopes   []moduleops.SettingScope      `json:"allowed_scopes"`
	Presentation    moduleops.SettingPresentation `json:"presentation"`
	Validation      moduleops.SettingValidation   `json:"validation"`
	SecretReference bool                          `json:"secret_reference"`
	Effective       SettingValueResponse          `json:"effective"`
	TenantOverride  *SettingValueResponse         `json:"tenant_override"`
}

type SettingsResponse struct {
	Module   string            `json:"module"`
	Settings []SettingResponse `json:"settings"`
}

type PatchSettingsRequest struct {
	Changes []PatchSettingRequest `json:"changes" binding:"required,min=1,dive"`
}

type PatchSettingRequest struct {
	Key             string          `json:"key" binding:"required"`
	Value           json.RawMessage `json:"value,omitempty"`
	SecretReference string          `json:"secret_ref,omitempty"`
	Clear           bool            `json:"clear,omitempty"`
	ExpectedVersion int64           `json:"expected_version" binding:"min=0"`
}

// NewController builds the shared settings use cases for one logical module.
func NewController(provider moduleops.Provider, store SettingsStore) (*Controller, error) {
	if provider == nil {
		return nil, fmt.Errorf("module settings provider is required")
	}
	if store == nil {
		return nil, fmt.Errorf("module settings store is required")
	}
	descriptor := provider.OperationalDescriptor()
	if !hasSettingsCapability(descriptor.Capabilities) {
		return nil, fmt.Errorf("module %q does not declare settings capability", descriptor.Module)
	}
	reader, err := moduleops.NewSettingsReader(descriptor.Module, descriptor.Settings, store)
	if err != nil {
		return nil, err
	}
	manager, err := moduleops.NewSettingsManager(descriptor.Module, descriptor.Settings, store)
	if err != nil {
		return nil, err
	}
	return &Controller{
		module: descriptor.Module,
		reader: reader, manager: manager,
	}, nil
}

func RegisterRoutes(router gin.IRoutes, controller *Controller) error {
	if controller == nil {
		return fmt.Errorf("module settings controller is required")
	}
	return httpx.RegisterRoutes(router, controller, Routes(controller.module))
}

func Routes(module string) []httpx.RouteDef[*Controller] {
	return RouteDefinitions(module,
		func(controller *Controller) gin.HandlerFunc { return controller.get },
		func(controller *Controller) gin.HandlerFunc { return controller.patch },
	)
}

// RouteDefinitions keeps runtime registration and module-scoped Swagger
// projections derived from the same Base-owned settings contract.
func RouteDefinitions[Deps any](module string, get, patch func(Deps) gin.HandlerFunc) []httpx.RouteDef[Deps] {
	read := httpx.ResourceAction(module, "settings", httpx.ActionRead, "read module settings").Code
	write := httpx.ResourceAction(module, "settings", httpx.ActionWrite, "write module settings").Code
	return []httpx.RouteDef[Deps]{
		{
			Name: "ModuleSettingsGet", Method: http.MethodGet, Path: SettingsPath,
			Handler: func(deps Deps) gin.HandlerFunc {
				return httpx.RequireExactPermissionMiddleware(string(read))(get(deps))
			},
			Doc:      swaggerparams.RouteDoc{Tag: module + "-settings", Summary: "Get effective module settings", ResponseType: "httpapi.SettingsResponse", ResponseImport: "github.com/irovee/starter-base/moduleops/httpapi"},
			Security: httpx.RouteSecurity{Permission: httpx.Permission(read)},
		},
		{
			Name: "ModuleSettingsPatch", Method: http.MethodPatch, Path: SettingsPath,
			Handler: func(deps Deps) gin.HandlerFunc {
				return httpx.RequireExactPermissionMiddleware(string(write))(patch(deps))
			},
			Doc:      swaggerparams.RouteDoc{Tag: module + "-settings", Summary: "Update tenant module settings", ResponseType: "httpapi.SettingsResponse", ResponseImport: "github.com/irovee/starter-base/moduleops/httpapi"},
			Security: httpx.RouteSecurity{Permission: httpx.Permission(write)},
		},
	}
}

func (controller *Controller) get(c *gin.Context) {
	subject, _, ok := settingSubject(c)
	if !ok {
		return
	}
	response, err := controller.snapshot(c, subject)
	if err != nil {
		httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindInternal, "module_settings.read_failed", "module settings could not be loaded", err), nil)
		return
	}
	httpx.WriteOK(c, response)
}

func (controller *Controller) patch(c *gin.Context) {
	subject, actor, ok := settingSubject(c)
	if !ok {
		return
	}
	var request PatchSettingsRequest
	if err := httpx.BindJSONWithOptions(c, &request, httpx.BindOptions{}); err != nil {
		httpx.WriteError(c, err, nil)
		return
	}
	mutations := make([]moduleops.SettingMutation, 0, len(request.Changes))
	for _, change := range request.Changes {
		mutations = append(mutations, moduleops.SettingMutation{
			Key: strings.TrimSpace(change.Key), Value: change.Value,
			SecretRef: strings.TrimSpace(change.SecretReference), Clear: change.Clear,
			ExpectedVersion: change.ExpectedVersion,
		})
	}
	if err := controller.manager.Apply(c.Request.Context(), moduleops.SettingScopeTenant, subject, mutations, actor); err != nil {
		kind, code, message := baseerrors.KindValidation, "module_settings.invalid", err.Error()
		if errors.Is(err, moduleops.ErrSettingVersionConflict) {
			kind, code, message = baseerrors.KindConflict, "module_settings.version_conflict", "module settings changed since this page was loaded"
		}
		httpx.WriteError(c, baseerrors.NewWithCode(kind, code, message, err), nil)
		return
	}
	response, err := controller.snapshot(c, subject)
	if err != nil {
		httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindInternal, "module_settings.read_failed", "module settings were saved but could not be reloaded", err), nil)
		return
	}
	httpx.WriteOK(c, response)
}

func (controller *Controller) snapshot(c *gin.Context, subject moduleops.SettingSubject) (SettingsResponse, error) {
	snapshots, err := controller.reader.Snapshot(c.Request.Context(), subject)
	if err != nil {
		return SettingsResponse{}, err
	}
	settings := make([]SettingResponse, 0, len(snapshots))
	for _, snapshot := range snapshots {
		definition := snapshot.Definition
		item := SettingResponse{
			Key: definition.Key, Type: definition.Type,
			AllowedScopes: append([]moduleops.SettingScope(nil), definition.AllowedScopes...),
			Presentation:  definition.Presentation, Validation: definition.Validation,
			SecretReference: definition.SecretReference,
		}
		if snapshot.Found {
			item.Effective = responseValue(snapshot.Resolved.Value, snapshot.Resolved.SecretRef, snapshot.Resolved.Scope, snapshot.Resolved.Version, snapshot.Resolved.Default, definition.SecretReference)
		}
		if snapshot.TenantOverride != nil {
			value := snapshot.TenantOverride
			override := responseValue(value.Value, value.SecretRef, value.Scope, value.Version, false, definition.SecretReference)
			item.TenantOverride = &override
		}
		settings = append(settings, item)
	}
	sort.SliceStable(settings, func(i, j int) bool {
		if settings[i].Presentation.Category == settings[j].Presentation.Category {
			return settings[i].Presentation.Order < settings[j].Presentation.Order
		}
		return settings[i].Presentation.Category < settings[j].Presentation.Category
	})
	return SettingsResponse{Module: controller.module, Settings: settings}, nil
}

func settingSubject(c *gin.Context) (moduleops.SettingSubject, string, bool) {
	claims, tenantID, ok := httpx.RequireSubjectTenantClaims(c, httpx.AuthTenantPolicy{
		UnauthorizedCode:     "auth.unauthorized",
		UnauthorizedMessage:  "authenticated subject is required",
		MissingTenantCode:    "tenant.required",
		MissingTenantMessage: "authenticated tenant is required",
	})
	if !ok {
		return moduleops.SettingSubject{}, "", false
	}
	return moduleops.SettingSubject{
		AppID: strings.TrimSpace(claims.AppID), TenantID: tenantID.String(), UserID: strings.TrimSpace(claims.Subject),
	}, strings.TrimSpace(claims.Subject), true
}

func responseValue(value json.RawMessage, secretRef string, scope moduleops.SettingScope, version int64, defaultValue, secret bool) SettingValueResponse {
	source := string(scope)
	if defaultValue {
		source = "default"
	}
	response := SettingValueResponse{Source: source, Scope: scope, Version: version, Configured: len(value) > 0 || strings.TrimSpace(secretRef) != ""}
	if !secret {
		response.Value = append(json.RawMessage(nil), value...)
	}
	return response
}

func hasSettingsCapability(capabilities []moduleops.Capability) bool {
	for _, capability := range capabilities {
		if capability == moduleops.CapabilitySettings {
			return true
		}
	}
	return false
}
