package validation

// CodeDefinition describes one stable validation code emitted by base gates.
type CodeDefinition struct {
	Code        string
	Category    string
	Description string
}

const (
	// CodeMigrationPolicy identifies SQL migration policy violations.
	CodeMigrationPolicy = "migration_policy"
	// CodeRuntimeImportBoundary identifies runtime imports of generator-only packages.
	CodeRuntimeImportBoundary = "runtime_import_boundary"
	// CodeModuleInternalImportBoundary identifies imports of another module's internal packages.
	CodeModuleInternalImportBoundary = "module_internal_import_boundary"
	// CodeOpenAPIResourceMissing identifies missing OpenAPI resource routes.
	CodeOpenAPIResourceMissing = "swagger.resource_missing"
	// CodeOpenAPIFieldMissing identifies missing OpenAPI field documentation.
	CodeOpenAPIFieldMissing = "swagger.field_missing"
	// CodeOpenAPIParseFailed identifies invalid Swagger/OpenAPI artifacts.
	CodeOpenAPIParseFailed = "swagger.parse_failed"
	// CodeOpenAPIRemovedSearch identifies stale generated search query parameters.
	CodeOpenAPIRemovedSearch = "swagger.removed_search"
	// CodeOpenAPIListQueryContract identifies missing list query parameters.
	CodeOpenAPIListQueryContract = "swagger.list_query_contract"
	// CodeDocsMissing identifies missing required documentation artifacts.
	CodeDocsMissing = "docs.missing"
	// CodeDecisionMissing identifies custom module code without an ADR.
	CodeDecisionMissing = "decision.missing"
	// CodeModuleContractMissing identifies a module missing the base.Module surface.
	CodeModuleContractMissing = "module_contract.missing"
	// CodeModuleContractTestMissing identifies a module missing basecontract tests.
	CodeModuleContractTestMissing = "module_contract.test_missing"
	// CodeAgentContractMissing identifies a direct module without its scoped coding-agent contract.
	CodeAgentContractMissing = "agent_contract.missing"
	// CodeAgentContractInvalid identifies malformed coding-agent contract content.
	CodeAgentContractInvalid = "agent_contract.invalid"
	// CodeAgentContractIdentity identifies a logical module, directory, or inheritance mismatch.
	CodeAgentContractIdentity = "agent_contract.identity"
	// CodeAgentContractSource identifies a missing or out-of-scope canonical source.
	CodeAgentContractSource = "agent_contract.source"
	// CodeAgentContractScope identifies nested contracts or private cross-module references.
	CodeAgentContractScope = "agent_contract.scope"
	// CodeAgentContractGlobalDuplication identifies copied repository-global instructions.
	CodeAgentContractGlobalDuplication = "agent_contract.global_duplication"
	// CodeModuleOperationsInventoryInvalid identifies malformed or unreadable adoption inventories.
	CodeModuleOperationsInventoryInvalid = "module_operations.inventory_invalid"
	// CodeModuleOperationsInventoryMissing identifies modules omitted from the adoption inventory.
	CodeModuleOperationsInventoryMissing = "module_operations.inventory_missing"
	// CodeModuleOperationsInventoryStale identifies inventory entries without a matching module.
	CodeModuleOperationsInventoryStale = "module_operations.inventory_stale"
	// CodeModuleOperationsStatusInvalid identifies unsupported adoption statuses.
	CodeModuleOperationsStatusInvalid = "module_operations.status_invalid"
	// CodeModuleOperationsProviderMissing identifies conformant modules missing the provider contract.
	CodeModuleOperationsProviderMissing = "module_operations.provider_missing"
	// CodeModuleOperationsProviderUntracked identifies providers inconsistent with inventory status.
	CodeModuleOperationsProviderUntracked = "module_operations.provider_untracked"
	// CodeModuleOperationsExceptionInvalid identifies incomplete or malformed adoption exceptions.
	CodeModuleOperationsExceptionInvalid = "module_operations.exception_invalid"
	// CodeModuleOperationsExceptionExpired identifies overdue adoption exceptions.
	CodeModuleOperationsExceptionExpired = "module_operations.exception_expired"
	// CodeModuleOperationsCronBypass identifies cron environment keys without a matching moduleops scheduled-job declaration.
	CodeModuleOperationsCronBypass = "module_operations.cron_bypass"
	// CodeResourceSourceMissingDefinition identifies entity-first CRUD resources.
	CodeResourceSourceMissingDefinition = "resource_source.missing_definition"
	// CodeResourceSourceBaselineStale identifies converted legacy resources still listed in the baseline.
	CodeResourceSourceBaselineStale = "resource_source.baseline_stale"
	// CodeResourceSourceBaselineInvalid identifies malformed or unreadable legacy resource baselines.
	CodeResourceSourceBaselineInvalid = "resource_source.baseline_invalid"
	// CodeGeneratedResourceRegistryMissing identifies ResourceDefinition packages missing generated registries.
	CodeGeneratedResourceRegistryMissing = "generated_resource_registry_missing"
	// CodeGeneratedFileMissing identifies missing generated outputs.
	CodeGeneratedFileMissing = "generated.file_missing"
	// CodeGeneratedFileExtra identifies stale generated outputs.
	CodeGeneratedFileExtra = "generated.file_extra"
	// CodeGeneratedFileStale identifies generated outputs that differ from regeneration.
	CodeGeneratedFileStale = "generated.file_stale"
	// CodeGeneratedManifestMissing identifies a missing generated-artifact manifest.
	CodeGeneratedManifestMissing = "generated.manifest_missing"
	// CodeGeneratedManifestVersion identifies an unsupported manifest schema version.
	CodeGeneratedManifestVersion = "generated.manifest_version"
	// CodeGeneratedManifestGenerator identifies an unsupported manifest generator name.
	CodeGeneratedManifestGenerator = "generated.manifest_generator"
	// CodeGeneratedManifestGeneratorVersion identifies a stale manifest generator version.
	CodeGeneratedManifestGeneratorVersion = "generated.manifest_generator_version"
	// CodeGeneratedManifestMissingFile identifies manifest entries whose files are absent.
	CodeGeneratedManifestMissingFile = "generated.manifest_missing_file"
	// CodeGeneratedManifestDrift identifies manifest checksum drift.
	CodeGeneratedManifestDrift = "generated.manifest_drift"
	// CodeGeneratedManifestUntrackedFile identifies generated files missing from the manifest.
	CodeGeneratedManifestUntrackedFile = "generated.manifest_untracked_file"
	// CodeGeneratedManifestSchema identifies malformed manifest content.
	CodeGeneratedManifestSchema = "generated.manifest_schema"
	// CodeGeneratedManifestDuplicateFile identifies duplicate manifest file entries.
	CodeGeneratedManifestDuplicateFile = "generated.manifest_duplicate_file"
	// CodeGeneratedArtifactOwnership identifies authored files duplicating generated-owned roles.
	CodeGeneratedArtifactOwnership = "generated.artifact_ownership"
	// CodeGeneratedHeaderMissing identifies generated Go artifacts missing the required header.
	CodeGeneratedHeaderMissing = "generated.header_missing"
	// CodeGeneratedHeaderVersion identifies generated Go artifacts missing the generator version marker.
	CodeGeneratedHeaderVersion = "generated.header_version"
	// CodeGinLogger identifies direct Gin logger middleware use.
	CodeGinLogger = "gin_logger"
	// CodeGinRecovery identifies direct Gin recovery middleware use.
	CodeGinRecovery = "gin_recovery"
	// CodeGinNew identifies direct Gin engine construction.
	CodeGinNew = "gin_new"
	// CodeRouterSecurityDisabled identifies router security disabled in production config.
	CodeRouterSecurityDisabled = "router_security_disabled"
	// CodeRouterAccessLogsDisabled identifies router access logs disabled in production config.
	CodeRouterAccessLogsDisabled = "router_access_logs_disabled"
	// CodeRouterReadinessMissing identifies missing readiness checks.
	CodeRouterReadinessMissing = "router_readiness_missing"
	// CodeServerConfigIncomplete identifies incomplete HTTP server limits/timeouts.
	CodeServerConfigIncomplete = "server_config_incomplete"
	// CodeProductionConfigIncomplete identifies incomplete production HTTP/router config.
	CodeProductionConfigIncomplete = "production_config_incomplete"
	// CodeNilReadiness identifies nil readiness wiring.
	CodeNilReadiness = "nil_readiness"
	// CodeDirectJSONError identifies direct JSON error responses.
	CodeDirectJSONError = "direct_json_error"
	// CodeDirectJSONSuccess identifies direct JSON success responses.
	CodeDirectJSONSuccess = "direct_json_success"
	// CodeDirectTransaction identifies direct transaction orchestration outside base transaction manager.
	CodeDirectTransaction = "direct_transaction"
	// CodeDeprecatedServerConfig identifies stale server config loading.
	CodeDeprecatedServerConfig = "deprecated_server_config"
	// CodeLegacySearchField identifies removed SearchField naming.
	CodeLegacySearchField = "legacy_search_field"
	// CodeRawSQL identifies ad hoc raw SQL outside approved builders/repositories.
	CodeRawSQL = "raw_sql"
	// CodeCRUDAuthorizationMissing identifies CRUD resources missing explicit policy/public-resource config.
	CodeCRUDAuthorizationMissing = "crud_authorization_missing"
	// CodeEmptyGoFile identifies empty Go source files.
	CodeEmptyGoFile = "empty_go_file"
	// CodeInvalidGoFile identifies Go files that fail to parse.
	CodeInvalidGoFile = "invalid_go_file"
	// CodeStaleRepositoryConstructor identifies stale unchecked repository constructors.
	CodeStaleRepositoryConstructor = "stale_repository_constructor"
	// CodeMissingDTOType identifies Swagger-referenced DTO types that do not exist.
	CodeMissingDTOType = "missing_dto_type"
	// CodeSwaggerContractMissingType identifies Swagger route docs referencing undeclared types.
	CodeSwaggerContractMissingType = "swagger_contract_missing_type"
	// CodeSwaggerContractMissingRouter identifies Swagger docs missing @Router annotations.
	CodeSwaggerContractMissingRouter = "swagger_contract_missing_router"
	// CodeSwaggerContractInvalidRouter identifies invalid Swagger @Router annotations.
	CodeSwaggerContractInvalidRouter = "swagger_contract_invalid_router"
	// CodeSwaggerContractDuplicateRouter identifies duplicate Swagger method/path annotations.
	CodeSwaggerContractDuplicateRouter = "swagger_contract_duplicate_router"
	// CodeSwaggerContractRemovedSearch identifies Swagger docs exposing removed search parameters.
	CodeSwaggerContractRemovedSearch = "swagger_contract_removed_search"
	// CodeSwaggerContractListQuery identifies Swagger docs missing required list query params.
	CodeSwaggerContractListQuery = "swagger_contract_list_query"
	// CodeSwaggerContractParseFailed identifies Swagger artifacts that fail to parse.
	CodeSwaggerContractParseFailed = "swagger_contract_parse_failed"
	// CodeGORMBoundaryImport identifies forbidden GORM imports.
	CodeGORMBoundaryImport = "gorm_boundary_import"
	// CodeSQLBoundaryImport identifies forbidden database/sql imports.
	CodeSQLBoundaryImport = "sql_boundary_import"
	// CodeGORMBoundaryCall identifies direct GORM-style calls outside persistence ownership.
	CodeGORMBoundaryCall = "gorm_boundary_call"
	// CodeHandlerRepositoryImport identifies HTTP handlers importing repositories.
	CodeHandlerRepositoryImport = "handler_repository_import"
	// CodeUsecaseHTTPImport identifies application-layer net/http imports.
	CodeUsecaseHTTPImport = "usecase_http_import"
	// CodeRepositoryUsecaseImport identifies repository imports of usecase packages.
	CodeRepositoryUsecaseImport = "repository_usecase_import"
	// CodeUsecaseRepositoryImport identifies usecase imports of concrete repository packages.
	CodeUsecaseRepositoryImport = "usecase_repository_import"
	// CodeRepositoryAPIImport identifies repository imports of HTTP/API packages.
	CodeRepositoryAPIImport = "repository_api_import"
	// CodeUsecaseHTTPStatusConstant identifies HTTP status constants in usecase/service code.
	CodeUsecaseHTTPStatusConstant = "usecase_http_status_constant"
	// CodeRuntimeToolingImport identifies runtime imports of base tooling packages.
	CodeRuntimeToolingImport = "runtime_tooling_import"
	// CodeDomainHTTPDTOImport identifies domain imports of HTTP DTO packages.
	CodeDomainHTTPDTOImport = "domain_http_dto_import"
	// CodeTenantRequestableField identifies tenant fields exposed as client request input.
	CodeTenantRequestableField = "tenant_requestable_field"
	// CodeWorkflowHTTPHelperDuplicate identifies module-local workflow bind/write helpers.
	CodeWorkflowHTTPHelperDuplicate = "workflow_http_helper_duplicate"
	// CodeMetadataFieldBuilderDuplicate identifies module-local wrappers for base metadata field builders.
	CodeMetadataFieldBuilderDuplicate = "metadata_field_builder_duplicate"
	// CodeModuleLocalDBBootstrapDuplicate identifies authored module-local Postgres bootstrap logic that belongs in base.
	CodeModuleLocalDBBootstrapDuplicate = "module_local_db_bootstrap_duplicate"
	// CodeDBDependencyChainDuplicate identifies trivial DB-backed bootstrap dependency chains that should use base db helpers.
	CodeDBDependencyChainDuplicate = "db_dependency_chain_duplicate"
	// CodeBootstrapAuxWrapperDuplicate identifies named bootstrap Aux wrapper structs that should use httpapi.Deps or anonymous struct{} instead.
	CodeBootstrapAuxWrapperDuplicate = "bootstrap_aux_wrapper_duplicate"
	// CodeEmptyBootstrapAuxDuplicate identifies empty named bootstrap aux placeholder structs that should use anonymous struct{} instead.
	CodeEmptyBootstrapAuxDuplicate = "empty_bootstrap_aux_duplicate"
	// CodeRouterRuntimeHelperDuplicate identifies bootstrap-local deps-to-router handoff that should use base loaded router runtime helpers.
	CodeRouterRuntimeHelperDuplicate = "router_runtime_helper_duplicate"
	// CodeStandardPostgresRuntimeConfigDuplicate identifies module-local restatement of the standard Postgres runtime config contract.
	CodeStandardPostgresRuntimeConfigDuplicate = "standard_postgres_runtime_config_duplicate"
	// CodeStandardHTTPRuntimeConfigDuplicate identifies module-local restatement of the standard zero-dependency HTTP runtime config contract.
	CodeStandardHTTPRuntimeConfigDuplicate = "standard_http_runtime_config_duplicate"
	// CodeStandardHTTPRuntimeHelperDuplicate identifies zero-dependency HTTP entrypoints that still use the legacy generic loaded helper instead of the standard helper family.
	CodeStandardHTTPRuntimeHelperDuplicate = "standard_http_runtime_helper_duplicate"
	// CodeStandardRuntimeEnvHelperDuplicate identifies module-local env helper wrappers inside standard runtime config packages.
	CodeStandardRuntimeEnvHelperDuplicate = "standard_runtime_env_helper_duplicate"
	// CodeSpecCheckedRepositoryBootstrapDuplicate identifies bootstrap-local direct spec-checked repository construction that should use base db helpers.
	CodeSpecCheckedRepositoryBootstrapDuplicate = "spec_checked_repository_bootstrap_duplicate"
	// CodeCRUDAuditLifecycleDuplicate identifies authored CRUD constructors repeating the standard ID/audit lifecycle.
	CodeCRUDAuditLifecycleDuplicate = "crud_audit_lifecycle_duplicate"
	// CodeCRUDConstructorWrapperDuplicate identifies authored CRUD constructors rebuilding standard base wrapper composition.
	CodeCRUDConstructorWrapperDuplicate = "crud_constructor_wrapper_duplicate"
	// CodeRepositoryConstructorWrapperDuplicate identifies module-local repository constructors that only wrap BaseRepository around a spec-backed base port.
	CodeRepositoryConstructorWrapperDuplicate = "repository_constructor_wrapper_duplicate"
	// CodeGeneratedCRUDHandlerBootstrapDuplicate identifies bootstrap code that hand-feeds spec-backed repos into HTTP deps even though generated CRUD handlers already exist.
	CodeGeneratedCRUDHandlerBootstrapDuplicate = "generated_crud_handler_bootstrap_duplicate"
	// CodeGeneratedCRUDRouteSurfaceStale identifies generated CRUD route artifacts that have not been regenerated onto the handler-set surface.
	CodeGeneratedCRUDRouteSurfaceStale = "generated_crud_route_surface_stale"
	// CodeGeneratedValidatedCRUDHandlerConstructorDuplicate identifies authored HTTP validated CRUD constructors that restate generated metadata/mappers even though the generated validated handler surface exists.
	CodeGeneratedValidatedCRUDHandlerConstructorDuplicate = "generated_validated_crud_handler_constructor_duplicate"
	// CodeGeneratedValidatedCRUDHandlerBootstrapDuplicate identifies bootstrap code that hand-builds multiple spec-backed validated CRUD handlers even though the generated validated handler-set surface exists.
	CodeGeneratedValidatedCRUDHandlerBootstrapDuplicate = "generated_validated_crud_handler_bootstrap_duplicate"
	// CodeGeneratedHookedCRUDHandlerBootstrapDuplicate identifies bootstrap code that hand-builds multiple spec-backed hook-aware CRUD handlers even though the generated hook-aware handler-set surface exists.
	CodeGeneratedHookedCRUDHandlerBootstrapDuplicate = "generated_hooked_crud_handler_bootstrap_duplicate"
	// CodeGeneratedHookedCRUDHandlerConstructorDuplicate identifies authored HTTP hook-aware CRUD constructors that restate generated metadata/mappers even though the generated hook-aware handler surface exists.
	CodeGeneratedHookedCRUDHandlerConstructorDuplicate = "generated_hooked_crud_handler_constructor_duplicate"
	// CodeCRUDHTTPHandlerWrapperDuplicate identifies authored HTTP CRUD handlers that only wrap a base Resource passthrough.
	CodeCRUDHTTPHandlerWrapperDuplicate = "crud_http_handler_wrapper_duplicate"
	// CodeHTTPPatchFieldHelperDuplicate identifies module-local DTO patch field reflection helpers that belong in base httpx.
	CodeHTTPPatchFieldHelperDuplicate = "http_patch_field_helper_duplicate"
	// CodeHTTPTenantHelperDuplicate identifies module-local tenant-required HTTP helpers that belong in base httpx.
	CodeHTTPTenantHelperDuplicate = "http_tenant_helper_duplicate"
	// CodeHTTPAuthContextHelperDuplicate identifies authored HTTP handlers resolving auth claims directly instead of using base httpx helpers.
	CodeHTTPAuthContextHelperDuplicate = "http_auth_context_helper_duplicate"
	// CodeHTTPPermissionHelperDuplicate identifies module-local HTTP permission parsing, matching, or ordered route-rule wrappers that belong in base auth/httpx.
	CodeHTTPPermissionHelperDuplicate = "http_permission_helper_duplicate"
	// CodeHTTPCRUDRoutePolicyHelperDuplicate identifies module-local CRUD route-permission expansion helpers that belong in base httpx.
	CodeHTTPCRUDRoutePolicyHelperDuplicate = "http_crud_route_policy_helper_duplicate"
	// CodeHTTPCRUDRouteRegistrarDuplicate identifies module-local runtime CRUD route registrars that belong in base httpx.
	CodeHTTPCRUDRouteRegistrarDuplicate = "http_crud_route_registrar_duplicate"
	// CodeHTTPExactRoutePolicyHelperDuplicate identifies module-local exact route-permission append helpers that belong in base httpx.
	CodeHTTPExactRoutePolicyHelperDuplicate = "http_exact_route_policy_helper_duplicate"
	// CodeHTTPMappedCRUDResourceConstructorDuplicate identifies authored HTTP CRUD resource constructors that should use mapped base helpers.
	CodeHTTPMappedCRUDResourceConstructorDuplicate = "http_mapped_crud_resource_constructor_duplicate"
	// CodeHTTPRouteHandlerConstructionDuplicate identifies typed route metadata rebuilding handlers or custom handler sets at request time.
	CodeHTTPRouteHandlerConstructionDuplicate = "http_route_handler_construction_duplicate"
	// CodeHTTPTenantGuardedCRUDHandlerDuplicate identifies authored tenant-guarded CRUD HTTP handlers that duplicate the base guarded CRUD transport.
	CodeHTTPTenantGuardedCRUDHandlerDuplicate = "http_tenant_guarded_crud_handler_duplicate"
	// CodeHTTPSwaggerUIRegistrationDuplicate identifies module-local Swagger UI route registration that duplicates base httpx helper wiring.
	CodeHTTPSwaggerUIRegistrationDuplicate = "http_swagger_ui_registration_duplicate"
	// CodeHTTPCRUDRouteBindingDuplicate identifies router-local nil-check CRUD route registration boilerplate that should use base bindings.
	CodeHTTPCRUDRouteBindingDuplicate = "http_crud_route_binding_duplicate"
	// CodeWorkflowAuditLifecycleDuplicate identifies authored workflow constructors repeating the standard ID/audit lifecycle.
	CodeWorkflowAuditLifecycleDuplicate = "workflow_audit_lifecycle_duplicate"
	// CodeGeneratedArtifactHeader identifies generated files missing required monkgen metadata.
	CodeGeneratedArtifactHeader = "generated_artifact_header"
	// CodeCompatLegacySearchFieldFile identifies removed generated search field files.
	CodeCompatLegacySearchFieldFile = "compat_legacy_search_field_file"
	// CodeCompatEmptyGoFile identifies empty Go files in compatibility validation.
	CodeCompatEmptyGoFile = "compat_empty_go_file"
	// CodeCompatLegacySearchField identifies removed SearchField references.
	CodeCompatLegacySearchField = "compat_legacy_search_field"
	// CodeCompatUncheckedRepositoryConstructor identifies stale unchecked repository constructor calls.
	CodeCompatUncheckedRepositoryConstructor = "compat_unchecked_repository_constructor"
	// CodeCompatGeneratedCRUDRouteUsecase identifies stale generated CRUD route usecase wrappers.
	CodeCompatGeneratedCRUDRouteUsecase = "compat_generated_crud_route_usecase"
	// CodeCompatHealthScanFailed identifies compatibility health scan failures.
	CodeCompatHealthScanFailed = "compat_health_scan_failed"
	// CodeCompatResourceContractTests identifies resource definitions missing generated contract tests.
	CodeCompatResourceContractTests = "compat_resource_contract_tests"
	// CodeCompatRepositoryContractTests identifies repository specs missing generated contract tests.
	CodeCompatRepositoryContractTests = "compat_repository_contract_tests"
	// CodeCompatGeneratedManifestError identifies generated manifest read/build failures.
	CodeCompatGeneratedManifestError = "compat_generated_manifest_error"
	// CodeCompatBaseDocMissing identifies missing required base documentation files.
	CodeCompatBaseDocMissing = "compat_base_doc_missing"
	// CodeValidationCodeUnknown identifies unregistered validation codes.
	CodeValidationCodeUnknown = "validation.code_unknown"
	// CodeValidationCodeDuplicate identifies duplicated validation codes.
	CodeValidationCodeDuplicate = "validation.code_duplicate"
)

// Registry returns every validation code owned by base validators.
func Registry() []CodeDefinition {
	return []CodeDefinition{
		{Code: CodeMigrationPolicy, Category: "migration", Description: "SQL migration policy failed"},
		{Code: CodeRuntimeImportBoundary, Category: "architecture", Description: "runtime package imports generator or validation tooling"},
		{Code: CodeModuleInternalImportBoundary, Category: "architecture", Description: "module imports another module's internal package"},
		{Code: CodeOpenAPIResourceMissing, Category: "swagger", Description: "OpenAPI artifact is missing a resource route"},
		{Code: CodeOpenAPIFieldMissing, Category: "swagger", Description: "OpenAPI artifact is missing a resource field"},
		{Code: CodeOpenAPIParseFailed, Category: "swagger", Description: "OpenAPI artifact cannot be parsed"},
		{Code: CodeOpenAPIRemovedSearch, Category: "swagger", Description: "OpenAPI artifact exposes removed search query support"},
		{Code: CodeOpenAPIListQueryContract, Category: "swagger", Description: "OpenAPI list operation is missing required query parameters"},
		{Code: CodeDocsMissing, Category: "docs", Description: "required production documentation is missing"},
		{Code: CodeDecisionMissing, Category: "architecture", Description: "custom module code is missing an accepted ADR"},
		{Code: CodeModuleContractMissing, Category: "architecture", Description: "module is missing the base.Module contract surface"},
		{Code: CodeModuleContractTestMissing, Category: "architecture", Description: "module is missing reusable basecontract tests"},
		{Code: CodeAgentContractMissing, Category: "architecture", Description: "direct module is missing its scoped coding-agent contract"},
		{Code: CodeAgentContractInvalid, Category: "architecture", Description: "coding-agent contract is malformed or incomplete"},
		{Code: CodeAgentContractIdentity, Category: "architecture", Description: "coding-agent contract identity or inheritance is incorrect"},
		{Code: CodeAgentContractSource, Category: "architecture", Description: "coding-agent contract canonical source is missing or invalid"},
		{Code: CodeAgentContractScope, Category: "architecture", Description: "coding-agent contract violates module scope"},
		{Code: CodeAgentContractGlobalDuplication, Category: "architecture", Description: "coding-agent contract duplicates repository-global instructions"},
		{Code: CodeModuleOperationsInventoryInvalid, Category: "architecture", Description: "module operations adoption inventory cannot be read or parsed"},
		{Code: CodeModuleOperationsInventoryMissing, Category: "architecture", Description: "module is missing from the module operations adoption inventory"},
		{Code: CodeModuleOperationsInventoryStale, Category: "architecture", Description: "module operations adoption inventory references a missing module"},
		{Code: CodeModuleOperationsStatusInvalid, Category: "architecture", Description: "module operations adoption status is unsupported"},
		{Code: CodeModuleOperationsProviderMissing, Category: "architecture", Description: "conformant module is missing its module operations provider"},
		{Code: CodeModuleOperationsProviderUntracked, Category: "architecture", Description: "module operations provider does not match the recorded adoption status"},
		{Code: CodeModuleOperationsExceptionInvalid, Category: "architecture", Description: "module operations adoption exception is incomplete or malformed"},
		{Code: CodeModuleOperationsExceptionExpired, Category: "architecture", Description: "module operations adoption exception review deadline has expired"},
		{Code: CodeModuleOperationsCronBypass, Category: "architecture", Description: "cron environment key has no matching moduleops scheduled-job declaration"},
		{Code: CodeResourceSourceMissingDefinition, Category: "generation", Description: "normal CRUD resource is entity-first instead of resource-definition-first"},
		{Code: CodeResourceSourceBaselineStale, Category: "generation", Description: "legacy resource source baseline still lists a converted or removed resource"},
		{Code: CodeResourceSourceBaselineInvalid, Category: "generation", Description: "legacy resource source baseline cannot be read or parsed"},
		{Code: CodeGeneratedResourceRegistryMissing, Category: "generation", Description: "resource definition package is missing its generated resource registry"},
		{Code: CodeGeneratedFileMissing, Category: "generation", Description: "generated output is missing"},
		{Code: CodeGeneratedFileExtra, Category: "generation", Description: "stale generated output exists"},
		{Code: CodeGeneratedFileStale, Category: "generation", Description: "generated output is stale"},
		{Code: CodeGeneratedManifestMissing, Category: "generation", Description: "generated-artifact manifest is missing"},
		{Code: CodeGeneratedManifestVersion, Category: "generation", Description: "generated-artifact manifest schema version is unsupported"},
		{Code: CodeGeneratedManifestGenerator, Category: "generation", Description: "generated-artifact manifest generator is unsupported"},
		{Code: CodeGeneratedManifestGeneratorVersion, Category: "generation", Description: "generated-artifact manifest generator version is stale"},
		{Code: CodeGeneratedManifestMissingFile, Category: "generation", Description: "generated-artifact manifest references a missing file"},
		{Code: CodeGeneratedManifestDrift, Category: "generation", Description: "generated-artifact manifest checksum drift detected"},
		{Code: CodeGeneratedManifestUntrackedFile, Category: "generation", Description: "generated artifact is not tracked by the manifest"},
		{Code: CodeGeneratedManifestSchema, Category: "generation", Description: "generated-artifact manifest is malformed"},
		{Code: CodeGeneratedManifestDuplicateFile, Category: "generation", Description: "generated-artifact manifest contains duplicate file entries"},
		{Code: CodeGeneratedArtifactOwnership, Category: "generation", Description: "authored artifact duplicates a generated-owned CRUD role"},
		{Code: CodeGeneratedHeaderMissing, Category: "generation", Description: "generated Go artifact is missing the generated header"},
		{Code: CodeGeneratedHeaderVersion, Category: "generation", Description: "generated Go artifact is missing the generator version marker"},
		{Code: CodeGinLogger, Category: "production", Description: "direct Gin logger middleware is used instead of base HTTP logging"},
		{Code: CodeGinRecovery, Category: "production", Description: "direct Gin recovery middleware is used instead of base HTTP recovery"},
		{Code: CodeGinNew, Category: "production", Description: "direct Gin engine construction bypasses base router setup"},
		{Code: CodeRouterSecurityDisabled, Category: "production", Description: "router security is disabled"},
		{Code: CodeRouterAccessLogsDisabled, Category: "production", Description: "router access logs are disabled"},
		{Code: CodeRouterReadinessMissing, Category: "production", Description: "router readiness checks are missing"},
		{Code: CodeServerConfigIncomplete, Category: "production", Description: "HTTP server config is missing explicit production limits"},
		{Code: CodeProductionConfigIncomplete, Category: "production", Description: "production HTTP/router config is incomplete"},
		{Code: CodeNilReadiness, Category: "production", Description: "readiness check wiring is nil"},
		{Code: CodeDirectJSONError, Category: "production", Description: "handler writes direct JSON error response"},
		{Code: CodeDirectJSONSuccess, Category: "production", Description: "handler writes direct JSON success response"},
		{Code: CodeDirectTransaction, Category: "production", Description: "code uses direct transaction orchestration outside base transaction manager"},
		{Code: CodeDeprecatedServerConfig, Category: "production", Description: "deprecated server config loader is used"},
		{Code: CodeLegacySearchField, Category: "production", Description: "removed SearchField naming is used"},
		{Code: CodeRawSQL, Category: "production", Description: "ad hoc raw SQL is used outside approved builders or repositories"},
		{Code: CodeCRUDAuthorizationMissing, Category: "production", Description: "CRUD resource lacks explicit policy or public-resource declaration"},
		{Code: CodeEmptyGoFile, Category: "production", Description: "empty Go source file exists"},
		{Code: CodeInvalidGoFile, Category: "production", Description: "Go source cannot be parsed"},
		{Code: CodeStaleRepositoryConstructor, Category: "production", Description: "stale unchecked repository constructor is used"},
		{Code: CodeMissingDTOType, Category: "swagger", Description: "Swagger route docs reference a missing DTO type"},
		{Code: CodeSwaggerContractMissingType, Category: "swagger", Description: "Swagger route docs reference an undeclared type"},
		{Code: CodeSwaggerContractMissingRouter, Category: "swagger", Description: "Swagger route docs are missing @Router annotation"},
		{Code: CodeSwaggerContractInvalidRouter, Category: "swagger", Description: "Swagger @Router annotation is invalid"},
		{Code: CodeSwaggerContractDuplicateRouter, Category: "swagger", Description: "Swagger @Router annotation duplicates a method/path"},
		{Code: CodeSwaggerContractRemovedSearch, Category: "swagger", Description: "Swagger route docs expose removed search query support"},
		{Code: CodeSwaggerContractListQuery, Category: "swagger", Description: "Swagger route docs are missing required list query params"},
		{Code: CodeSwaggerContractParseFailed, Category: "swagger", Description: "Swagger artifact failed to parse"},
		{Code: CodeGORMBoundaryImport, Category: "architecture", Description: "GORM import appears outside repository/persistence ownership"},
		{Code: CodeSQLBoundaryImport, Category: "architecture", Description: "database/sql import appears outside repository/persistence ownership"},
		{Code: CodeGORMBoundaryCall, Category: "architecture", Description: "direct GORM-style persistence call appears outside repository/persistence ownership"},
		{Code: CodeHandlerRepositoryImport, Category: "architecture", Description: "HTTP handler imports repository or database clients"},
		{Code: CodeUsecaseHTTPImport, Category: "architecture", Description: "usecase or service code imports net/http instead of using a provider adapter"},
		{Code: CodeRepositoryUsecaseImport, Category: "architecture", Description: "repository code imports usecase packages instead of domain workflow contracts"},
		{Code: CodeUsecaseRepositoryImport, Category: "architecture", Description: "usecase code imports concrete repository packages instead of domain/base contracts"},
		{Code: CodeRepositoryAPIImport, Category: "architecture", Description: "repository code imports HTTP/API packages"},
		{Code: CodeUsecaseHTTPStatusConstant, Category: "architecture", Description: "usecase or service code uses HTTP status constants"},
		{Code: CodeRuntimeToolingImport, Category: "architecture", Description: "runtime code imports base tooling packages"},
		{Code: CodeDomainHTTPDTOImport, Category: "architecture", Description: "domain package imports HTTP DTO packages"},
		{Code: CodeTenantRequestableField, Category: "security", Description: "tenant field is exposed as client request input"},
		{Code: CodeWorkflowHTTPHelperDuplicate, Category: "architecture", Description: "module-local workflow HTTP helper duplicates base helper behavior"},
		{Code: CodeMetadataFieldBuilderDuplicate, Category: "architecture", Description: "module-local metadata field builder wraps base metadata behavior"},
		{Code: CodeModuleLocalDBBootstrapDuplicate, Category: "architecture", Description: "authored module-local Postgres bootstrap duplicates base DB open behavior"},
		{Code: CodeDBDependencyChainDuplicate, Category: "architecture", Description: "trivial DB-backed bootstrap dependency chains duplicate base db helper composition"},
		{Code: CodeBootstrapAuxWrapperDuplicate, Category: "architecture", Description: "named bootstrap Aux wrapper struct duplicates base httpapi.Deps or anonymous aux state behavior"},
		{Code: CodeEmptyBootstrapAuxDuplicate, Category: "architecture", Description: "empty named bootstrap Aux placeholder duplicates anonymous struct{} aux state"},
		{Code: CodeRouterRuntimeHelperDuplicate, Category: "architecture", Description: "bootstrap-local deps-to-router handoff duplicates the base loaded router runtime helper"},
		{Code: CodeStandardPostgresRuntimeConfigDuplicate, Category: "architecture", Description: "module-local standard Postgres runtime config contract duplicates the base embedded runtime settings and loader helper"},
		{Code: CodeStandardHTTPRuntimeConfigDuplicate, Category: "architecture", Description: "module-local standard zero-dependency HTTP runtime config contract duplicates the base embedded runtime settings and loader helper"},
		{Code: CodeStandardHTTPRuntimeHelperDuplicate, Category: "architecture", Description: "zero-dependency HTTP entrypoint duplicates the standard base helper family instead of using RunLoadedStandardRegisteredHTTPModule"},
		{Code: CodeStandardRuntimeEnvHelperDuplicate, Category: "architecture", Description: "standard runtime config package duplicates base env helper behavior with module-local wrappers"},
		{Code: CodeSpecCheckedRepositoryBootstrapDuplicate, Category: "architecture", Description: "bootstrap-local spec-checked repository construction duplicates the base db helper"},
		{Code: CodeCRUDAuditLifecycleDuplicate, Category: "architecture", Description: "authored CRUD constructor or lifecycle route duplicates base standard ID/audit lifecycle behavior"},
		{Code: CodeCRUDConstructorWrapperDuplicate, Category: "architecture", Description: "authored CRUD constructor rebuilds standard base wrapper composition instead of using the base helper"},
		{Code: CodeRepositoryConstructorWrapperDuplicate, Category: "architecture", Description: "module-local repository constructor wraps BaseRepository instead of wiring the base repository port directly"},
		{Code: CodeGeneratedCRUDHandlerBootstrapDuplicate, Category: "architecture", Description: "module bootstrap passes spec-backed CRUD repositories into HTTP deps even though generated CRUD handlers already exist"},
		{Code: CodeGeneratedCRUDRouteSurfaceStale, Category: "generation", Description: "generated CRUD route artifacts have not been regenerated onto the handler-set contract"},
		{Code: CodeGeneratedValidatedCRUDHandlerConstructorDuplicate, Category: "architecture", Description: "authored HTTP validated CRUD constructor restates generated metadata or mapper wiring even though generated validated handler constructors already exist"},
		{Code: CodeGeneratedValidatedCRUDHandlerBootstrapDuplicate, Category: "architecture", Description: "module bootstrap hand-builds multiple validated CRUD handlers even though generated validated handler-set construction already exists"},
		{Code: CodeGeneratedHookedCRUDHandlerBootstrapDuplicate, Category: "architecture", Description: "module bootstrap hand-builds multiple hook-aware CRUD handlers even though generated hook-aware handler-set construction already exists"},
		{Code: CodeGeneratedHookedCRUDHandlerConstructorDuplicate, Category: "architecture", Description: "authored HTTP hook-aware CRUD constructor restates generated metadata, mapper, or hook wiring even though generated hook-aware handler constructors already exist"},
		{Code: CodeCRUDHTTPHandlerWrapperDuplicate, Category: "architecture", Description: "authored CRUD HTTP handler only wraps a base Resource passthrough instead of returning httpx.CRUDHandler directly"},
		{Code: CodeHTTPPatchFieldHelperDuplicate, Category: "architecture", Description: "module-local DTO patch field reflection helper duplicates base httpx patch field extraction"},
		{Code: CodeHTTPTenantHelperDuplicate, Category: "architecture", Description: "module-local tenant-required HTTP helper duplicates base httpx tenant resolution"},
		{Code: CodeHTTPAuthContextHelperDuplicate, Category: "architecture", Description: "authored HTTP handler resolves auth claims directly instead of using base httpx auth-context helpers"},
		{Code: CodeHTTPPermissionHelperDuplicate, Category: "architecture", Description: "module-local HTTP permission parsing, matching, or ordered route-rule wrapper duplicates base auth/httpx helpers"},
		{Code: CodeHTTPCRUDRoutePolicyHelperDuplicate, Category: "architecture", Description: "module-local CRUD route-permission expansion helper duplicates base httpx CRUD route policy helpers"},
		{Code: CodeHTTPCRUDRouteRegistrarDuplicate, Category: "architecture", Description: "module-local runtime CRUD route registrar duplicates base httpx CRUD route registration"},
		{Code: CodeHTTPExactRoutePolicyHelperDuplicate, Category: "architecture", Description: "module-local exact route-permission append helper duplicates base httpx exact route policy helpers"},
		{Code: CodeHTTPMappedCRUDResourceConstructorDuplicate, Category: "architecture", Description: "authored HTTP CRUD resource constructor duplicates base mapped httpx CRUD helpers"},
		{Code: CodeHTTPRouteHandlerConstructionDuplicate, Category: "architecture", Description: "typed route metadata rebuilds handlers or custom handler sets instead of binding prebuilt handler deps"},
		{Code: CodeHTTPTenantGuardedCRUDHandlerDuplicate, Category: "architecture", Description: "authored tenant-guarded CRUD HTTP handler duplicates the base guarded CRUD transport"},
		{Code: CodeHTTPSwaggerUIRegistrationDuplicate, Category: "architecture", Description: "module-local Swagger UI route registration duplicates base httpx Swagger UI helper"},
		{Code: CodeHTTPCRUDRouteBindingDuplicate, Category: "architecture", Description: "router-local nil-check CRUD route wiring duplicates base httpx CRUD route bindings"},
		{Code: CodeWorkflowAuditLifecycleDuplicate, Category: "architecture", Description: "authored workflow constructor duplicates base standard ID/audit lifecycle behavior"},
		{Code: CodeGeneratedArtifactHeader, Category: "generation", Description: "generated Go artifact is missing required monkgen metadata"},
		{Code: CodeCompatLegacySearchFieldFile, Category: "compatibility", Description: "removed generated search field file exists"},
		{Code: CodeCompatEmptyGoFile, Category: "compatibility", Description: "empty Go source file exists"},
		{Code: CodeCompatLegacySearchField, Category: "compatibility", Description: "removed SearchField reference exists"},
		{Code: CodeCompatUncheckedRepositoryConstructor, Category: "compatibility", Description: "stale unchecked repository constructor is used"},
		{Code: CodeCompatGeneratedCRUDRouteUsecase, Category: "compatibility", Description: "generated CRUD route rebuilds CRUD usecases instead of using base HTTP resource wiring"},
		{Code: CodeCompatHealthScanFailed, Category: "compatibility", Description: "compatibility health scan failed"},
		{Code: CodeCompatResourceContractTests, Category: "compatibility", Description: "resource definitions and generated resource contract tests are out of sync"},
		{Code: CodeCompatRepositoryContractTests, Category: "compatibility", Description: "repository specs and generated repository contract tests are out of sync"},
		{Code: CodeCompatGeneratedManifestError, Category: "compatibility", Description: "generated manifest could not be read or built"},
		{Code: CodeCompatBaseDocMissing, Category: "compatibility", Description: "required base documentation file is missing"},
		{Code: CodeValidationCodeUnknown, Category: "validation", Description: "validation code is not registered"},
		{Code: CodeValidationCodeDuplicate, Category: "validation", Description: "validation code is duplicated"},
	}
}

// CodeSet returns validation codes keyed by code for validators and tests.
func CodeSet() map[string]CodeDefinition {
	defs := Registry()
	out := make(map[string]CodeDefinition, len(defs))
	for _, def := range defs {
		out[def.Code] = def
	}
	return out
}
