package main

import (
	"go/ast"
	"strings"
)

func parsePagination(doc *ast.CommentGroup) paginationInfo {
	info := paginationInfo{
		Mode:      "auto",
		CursorCol: "id",
	}
	if doc == nil {
		return info
	}
	for _, c := range doc.List {
		text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
		lower := strings.ToLower(text)
		var raw string
		switch {
		case strings.HasPrefix(lower, "pagination:"):
			raw = strings.TrimSpace(text[len("pagination:"):])
		case strings.HasPrefix(lower, "paginate:"):
			raw = strings.TrimSpace(text[len("paginate:"):])
		default:
			continue
		}
		values := parseKVTag(raw)
		if mode := values["mode"]; mode != "" {
			info.Mode = mode
		}
		cursor := values["cursor"]
		if cursor == "" {
			cursor = values["column"]
		}
		if cursor != "" {
			info.CursorCol = cursor
		}
		if v, ok := values["desc"]; ok {
			info.CursorDesc = parseBool(v)
		}
	}
	return info
}

func parseTenant(doc *ast.CommentGroup, fields []fieldInfo) tenantInfo {
	info := tenantInfo{
		Enabled:  false,
		Column:   "tenant_id",
		Required: false,
		Header:   "X-TENANT-ID",
	}
	autoEnabled := false
	if column, name := detectTenantField(fields); column != "" {
		info.Enabled = true
		info.Column = column
		info.FieldName = name
		autoEnabled = true
	}
	requiredSet := false
	if doc != nil {
		for _, c := range doc.List {
			text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
			lower := strings.ToLower(text)
			var raw string
			switch {
			case strings.HasPrefix(lower, "tenant:"):
				raw = strings.TrimSpace(text[len("tenant:"):])
			case strings.HasPrefix(lower, "multitenant:"):
				raw = strings.TrimSpace(text[len("multitenant:"):])
			default:
				continue
			}
			values := parseKVTag(raw)
			if v, ok := values["enabled"]; ok {
				info.Enabled = parseBool(v)
				autoEnabled = true
			}
			if v, ok := values["disabled"]; ok && parseBool(v) {
				info.Enabled = false
				autoEnabled = true
			}
			if column := values["column"]; column != "" {
				info.Column = column
			}
			if v, ok := values["required"]; ok {
				info.Required = parseBool(v)
				requiredSet = true
			}
			if header := values["header"]; header != "" {
				info.Header = header
			}
		}
	}
	if info.Enabled && !requiredSet {
		info.Required = true
	}
	if info.Enabled && info.FieldName == "" {
		info.FieldName = tenantFieldName(fields, info.Column)
	}
	if !info.Enabled && autoEnabled && !requiredSet {
		info.Required = false
	}
	return info
}

func parseSoftDelete(doc *ast.CommentGroup, fields []fieldInfo) softDeleteInfo {
	info := softDeleteInfo{
		Enabled:      false,
		Column:       "deleted_at",
		Mode:         "timestamp",
		IncludeParam: "include_deleted",
	}
	autoEnabled := false
	if column, mode := detectSoftDeleteField(fields); column != "" {
		info.Enabled = true
		info.Column = column
		info.Mode = mode
		autoEnabled = true
	}
	if doc == nil {
		return info
	}
	for _, c := range doc.List {
		text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
		lower := strings.ToLower(text)
		var raw string
		switch {
		case strings.HasPrefix(lower, "soft_delete:"):
			raw = strings.TrimSpace(text[len("soft_delete:"):])
		case strings.HasPrefix(lower, "softdelete:"):
			raw = strings.TrimSpace(text[len("softdelete:"):])
		default:
			continue
		}
		values := parseKVTag(raw)
		if v, ok := values["enabled"]; ok {
			info.Enabled = parseBool(v)
			autoEnabled = true
		}
		if v, ok := values["disabled"]; ok && parseBool(v) {
			info.Enabled = false
			autoEnabled = true
		}
		if column := values["column"]; column != "" {
			info.Column = column
		}
		if mode := values["mode"]; mode != "" {
			info.Mode = strings.ToLower(mode)
		}
		if param := values["param"]; param != "" {
			info.IncludeParam = param
		}
		if param := values["include_param"]; param != "" {
			info.IncludeParam = param
		}
	}
	if !info.Enabled && autoEnabled {
		return info
	}
	if info.Mode == "" {
		info.Mode = "timestamp"
	}
	if info.IncludeParam == "" {
		info.IncludeParam = "include_deleted"
	}
	return info
}

func parseEAVable(doc *ast.CommentGroup, tableName string) eavInfo {
	info := eavInfo{
		Enabled:    false,
		EntityName: tableName,
	}
	if doc == nil {
		return info
	}
	for _, c := range doc.List {
		text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
		lower := strings.ToLower(text)
		var raw string
		switch {
		case strings.HasPrefix(lower, "eav:"):
			raw = strings.TrimSpace(text[len("eav:"):])
		case strings.HasPrefix(lower, "eavable:"):
			raw = strings.TrimSpace(text[len("eavable:"):])
		default:
			continue
		}
		values := parseKVTag(raw)
		if v, ok := values["enabled"]; ok {
			info.Enabled = parseBool(v)
		}
		if v, ok := values["disabled"]; ok && parseBool(v) {
			info.Enabled = false
		}
		if entity := values["entity"]; entity != "" {
			info.EntityName = entity
		}
		if entity := values["entity_name"]; entity != "" {
			info.EntityName = entity
		}
	}
	return info
}

func detectSoftDeleteField(fields []fieldInfo) (string, string) {
	for _, f := range fields {
		if strings.EqualFold(f.Name, "DeletedAt") || f.Column == "deleted_at" {
			return f.Column, "timestamp"
		}
		if strings.EqualFold(f.Name, "IsDeleted") || f.Column == "is_deleted" {
			return f.Column, "bool"
		}
		if strings.HasSuffix(f.Name, "Deleted") && fieldIsBool(f) {
			return f.Column, "bool"
		}
	}
	return "", ""
}

func detectTenantField(fields []fieldInfo) (string, string) {
	for _, f := range fields {
		if strings.EqualFold(f.Name, "TenantID") {
			return f.Column, f.Name
		}
		if f.Column == "tenant_id" {
			return f.Column, f.Name
		}
	}
	return "", ""
}

func tenantFieldName(fields []fieldInfo, column string) string {
	if column == "" {
		return ""
	}
	for _, f := range fields {
		if f.Column == column {
			return f.Name
		}
	}
	return ""
}
