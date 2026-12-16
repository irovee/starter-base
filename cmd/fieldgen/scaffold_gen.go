package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func writeScaffolds(root string, modulePath string, domainPkg string, typeName string, fields []fieldInfo, updateDTO string, eavCfg eavInfo) error {
	if domainPkg == "" {
		domainPkg = strings.ToLower(typeName)
	}
	updateType := updateDTO
	if updateType == "" {
		updateType = typeName + "UpdateRequest"
	} else if strings.HasPrefix(updateType, "dto.") {
		updateType = strings.TrimPrefix(updateType, "dto.")
	}

	if err := writeDomainRepositoryPortScaffold(root, modulePath, domainPkg, typeName); err != nil {
		return err
	}
	if err := writeRepositoryScaffold(root, modulePath, domainPkg, typeName, eavCfg); err != nil {
		return err
	}
	if err := writeHandlerScaffold(root, modulePath, domainPkg, typeName, updateType, fields); err != nil {
		return err
	}
	return nil
}

func writeDomainRepositoryPortScaffold(root string, modulePath string, domainPkg string, typeName string) error {
	path := filepath.Join(root, "internal", "domain", domainPkg, "repository.go")
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	if fileExists(path) {
		return nil
	}
	var b strings.Builder
	b.WriteString("package " + domainPkg + "\n\n")
	b.WriteString("import \"github.com/irovee/starter-base/repository\"\n\n")
	b.WriteString("// Repository defines persistence operations for " + strings.ToLower(typeName) + "s.\n")
	b.WriteString("type Repository interface {\n")
	b.WriteString("\trepository.BaseRepositoryPort[" + typeName + ", string, FilterField]\n")
	b.WriteString("}\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeRepositoryScaffold(root string, modulePath string, domainPkg string, typeName string, eavCfg eavInfo) error {
	path := filepath.Join(root, "internal", "repository", "postgres", strings.ToLower(typeName)+"_repo.go")
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	if fileExists(path) {
		return nil
	}
	domainImport := modulePath + "/internal/domain/" + domainPkg
	var b strings.Builder
	b.WriteString("package postgres\n\n")
	b.WriteString("import (\n")
	if eavCfg.Enabled {
		b.WriteString("\t\"context\"\n")
		b.WriteString("\t\"github.com/irovee/starter-base/eav\"\n")
		b.WriteString("\t\"github.com/irovee/starter-base/query\"\n")
	}
	b.WriteString("\t\"github.com/irovee/starter-base/repository\"\n")
	b.WriteString("\t\"" + domainImport + "\"\n")
	b.WriteString("\t\"gorm.io/gorm\"\n")
	b.WriteString(")\n\n")
	b.WriteString("type " + typeName + "Repository struct {\n")
	b.WriteString("\t*repository.BaseRepository[" + domainPkg + "." + typeName + ", string, " + domainPkg + ".FilterField]\n")
	if eavCfg.Enabled {
		b.WriteString("\tdb *gorm.DB\n\teav eav.Store\n")
	}
	b.WriteString("}\n\n")
	b.WriteString("func New" + typeName + "Repository(db *gorm.DB) (*" + typeName + "Repository, error) {\n")
	b.WriteString("\tbase, err := repository.NewRepositoryFromSpecChecked(db, " + domainPkg + ".RepositorySpec)\n")
	b.WriteString("\tif err != nil {\n")
	b.WriteString("\t\treturn nil, err\n")
	b.WriteString("\t}\n")
	if eavCfg.Enabled {
		identityColumn := eavCfg.IdentityColumn
		if identityColumn == "" {
			identityColumn = "entity_id"
		}
		b.WriteString("\treturn &" + typeName + "Repository{BaseRepository: base, db: db, eav: eav.NewConfiguredStore(" + strconv.Quote(eavCfg.EntityName) + ", " + strconv.Quote(identityColumn) + ", " + strconv.FormatBool(eavCfg.IncludeEntityType) + ")}, nil\n")
	} else {
		b.WriteString("\treturn &" + typeName + "Repository{BaseRepository: base}, nil\n")
	}
	b.WriteString("}\n")
	if eavCfg.Enabled {
		b.WriteString("\nfunc (r *" + typeName + "Repository) Create(ctx context.Context, entity *" + domainPkg + "." + typeName + ") error {\n")
		b.WriteString("\treturn r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { if err := r.BaseRepository.WithTx(tx).Create(ctx, entity); err != nil { return err }; return r.eav.Replace(ctx, tx, entity) })\n}\n")
		b.WriteString("func (r *" + typeName + "Repository) Update(ctx context.Context, entity *" + domainPkg + "." + typeName + ") error {\n")
		b.WriteString("\treturn r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { if err := r.BaseRepository.WithTx(tx).Update(ctx, entity); err != nil { return err }; return r.eav.Replace(ctx, tx, entity) })\n}\n")
		b.WriteString("func (r *" + typeName + "Repository) Patch(ctx context.Context, entity *" + domainPkg + "." + typeName + ", fields []" + domainPkg + ".FilterField) error {\n")
		b.WriteString("\treturn r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error { if err := r.BaseRepository.WithTx(tx).Patch(ctx, entity, fields); err != nil { return err }; return r.eav.Replace(ctx, tx, entity) })\n}\n")
		b.WriteString("func (r *" + typeName + "Repository) GetByID(ctx context.Context, id string) (*" + domainPkg + "." + typeName + ", error) { entity, err := r.BaseRepository.GetByID(ctx, id); if err != nil { return nil, err }; if err := r.eav.Load(ctx, r.db, entity); err != nil { return nil, err }; return entity, nil }\n")
		b.WriteString("func (r *" + typeName + "Repository) GetOne(ctx context.Context, q query.Query[" + domainPkg + ".FilterField]) (*" + domainPkg + "." + typeName + ", error) { entity, err := r.BaseRepository.GetOne(ctx, q); if err != nil { return nil, err }; if err := r.eav.Load(ctx, r.db, entity); err != nil { return nil, err }; return entity, nil }\n")
		b.WriteString("func (r *" + typeName + "Repository) List(ctx context.Context, q query.Query[" + domainPkg + ".FilterField]) ([]" + domainPkg + "." + typeName + ", error) { items, err := r.BaseRepository.List(ctx, q); if err != nil { return nil, err }; for i := range items { if err := r.eav.Load(ctx, r.db, &items[i]); err != nil { return nil, err } }; return items, nil }\n")
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func writeHandlerScaffold(root string, modulePath string, domainPkg string, typeName string, updateType string, fields []fieldInfo) error {
	path := filepath.Join(root, "internal", "api", "httpapi", "handlers", strings.ToLower(typeName)+"_handler.go")
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	if fileExists(path) {
		return nil
	}
	dtoImport := modulePath + "/internal/api/httpapi/dto"
	domainImport := modulePath + "/internal/domain/" + domainPkg
	hasID := hasStringID(fields)
	hasCreatedAt := hasColumn(fields, "created_at")
	hasUpdatedAt := hasColumn(fields, "updated_at")
	useStringIDAuditHelper := hasID && hasCreatedAt && hasUpdatedAt
	needsTime := hasCreatedAt || hasUpdatedAt
	needsBeforeAdd := hasID || hasCreatedAt || hasUpdatedAt
	var b strings.Builder
	b.WriteString("package handlers\n\n")
	b.WriteString("import (\n")
	b.WriteString("\t\"context\"\n")
	if needsTime && !useStringIDAuditHelper {
		b.WriteString("\t\"time\"\n\n")
	} else {
		b.WriteString("\n")
	}
	b.WriteString("\t\"github.com/irovee/starter-base/httpx\"\n")
	b.WriteString("\t\"github.com/irovee/starter-base/query\"\n")
	if hasID && !useStringIDAuditHelper {
		b.WriteString("\tbaseusecase \"github.com/irovee/starter-base/usecase\"\n")
	}
	b.WriteString("\t\"" + dtoImport + "\"\n")
	b.WriteString("\t\"" + domainImport + "\"\n")
	b.WriteString(")\n\n")

	constructor := "NewCRUDDomainResource"
	if useStringIDAuditHelper {
		constructor = "NewStringIDAuditCRUDDomainResource"
	}
	b.WriteString("func New" + typeName + "Handler(repo " + domainPkg + ".Repository) (httpx.CRUDHandler, error) {\n")
	b.WriteString("\tresource, err := httpx." + constructor + "(httpx.CRUDDomainResourceConfig[\n")
	b.WriteString("\t\t" + domainPkg + "." + typeName + ",\n")
	b.WriteString("\t\t" + domainPkg + ".FilterField,\n")
	b.WriteString("\t\tdto." + typeName + "CreateRequest,\n")
	b.WriteString("\t\tdto." + updateType + ",\n")
	b.WriteString("\t\tdto." + typeName + "PatchRequest,\n")
	b.WriteString("\t\tdto." + typeName + "Response,\n")
	b.WriteString("\t]{\n")
	b.WriteString("\t\tRepo: repo,\n")
	b.WriteString("\t\tCreate: func(ctx context.Context, req dto." + typeName + "CreateRequest) (*" + domainPkg + "." + typeName + ", error) {\n")
	b.WriteString("\t\t\treturn " + domainPkg + "." + typeName + "CreateToDomain(req), nil\n")
	b.WriteString("\t\t},\n")
	b.WriteString("\t\tUpdate: func(ctx context.Context, entity *" + domainPkg + "." + typeName + ", req dto." + updateType + ") error {\n")
	b.WriteString("\t\t\t" + domainPkg + "." + typeName + "UpdateToDomain(entity, req)\n")
	b.WriteString("\t\t\treturn nil\n")
	b.WriteString("\t\t},\n")
	b.WriteString("\t\tPatch: func(ctx context.Context, entity *" + domainPkg + "." + typeName + ", req dto." + typeName + "PatchRequest) error {\n")
	b.WriteString("\t\t\t" + domainPkg + "." + typeName + "PatchToDomain(entity, req)\n")
	b.WriteString("\t\t\treturn nil\n")
	b.WriteString("\t\t},\n")
	b.WriteString("\t\tResponse: func(ctx context.Context, entity *" + domainPkg + "." + typeName + ") dto." + typeName + "Response {\n")
	b.WriteString("\t\t\treturn " + domainPkg + "." + typeName + "ToResponse(entity)\n")
	b.WriteString("\t\t},\n")
	b.WriteString("\t\tPublic: true,\n")
	if needsBeforeAdd && !useStringIDAuditHelper {
		b.WriteString("\t\tBeforeAdd: func(entity *" + domainPkg + "." + typeName + ") error {\n")
		if needsTime {
			b.WriteString("\t\t\tnow := time.Now().UTC()\n")
		}
		if hasID {
			b.WriteString("\t\t\tentity.ID = baseusecase.DefaultIDGenerator()\n")
		}
		if hasCreatedAt {
			b.WriteString("\t\t\tentity.CreatedAt = now\n")
		}
		if hasUpdatedAt {
			b.WriteString("\t\t\tentity.UpdatedAt = now\n")
		}
		b.WriteString("\t\t\treturn nil\n")
		b.WriteString("\t\t},\n")
	}
	if hasUpdatedAt && !useStringIDAuditHelper {
		b.WriteString("\t\tBeforeWrite: func(entity *" + domainPkg + "." + typeName + ") error {\n")
		b.WriteString("\t\t\tentity.UpdatedAt = time.Now().UTC()\n")
		b.WriteString("\t\t\treturn nil\n")
		b.WriteString("\t\t},\n")
	}
	b.WriteString("\t\tHTTP: httpx.DomainHTTPConfig[" + domainPkg + ".FilterField, dto." + typeName + "Response]{\n")
	b.WriteString("\t\t\tRegistry: " + domainPkg + ".Relations.Query,\n")
	b.WriteString("\t\t\tResourceDefinition: " + domainPkg + ".ResourceDefinition,\n")
	b.WriteString("\t\t\tRelationResourceDefinitions: " + domainPkg + ".RelationResourceDefinitions,\n")
	b.WriteString("\t\t\tQueryLimits: query.DefaultLimits(),\n")
	b.WriteString("\t\t\tListResponse: func(items []dto." + typeName + "Response, q query.Query[" + domainPkg + ".FilterField]) any {\n")
	b.WriteString("\t\t\t\treturn " + domainPkg + "." + typeName + "ListFromResponses(items, q)\n")
	b.WriteString("\t\t\t},\n")
	b.WriteString("\t\t},\n")
	b.WriteString("\t})\n")
	b.WriteString("\tif err != nil {\n")
	b.WriteString("\t\treturn nil, err\n")
	b.WriteString("\t}\n")
	b.WriteString("\treturn resource, nil\n")
	b.WriteString("}\n")

	return os.WriteFile(path, []byte(b.String()), 0o644)
}
