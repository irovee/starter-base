package main

func updateInputFields(fields []fieldInfo, updateUsesCreate bool) []fieldInfo {
	updateFields := make([]fieldInfo, 0)
	for _, f := range fields {
		if f.Relation {
			continue
		}
		if f.InputUpdate {
			if updateUsesCreate {
				// Update uses create request DTO; ignore update-only fields to avoid missing members.
				continue
			}
			updateFields = append(updateFields, f)
			continue
		}
		if updateUsesCreate && f.InputCreate {
			updateFields = append(updateFields, f)
		}
	}
	if len(updateFields) == 0 {
		for _, f := range fields {
			if f.Relation {
				continue
			}
			if f.InputCreate {
				updateFields = append(updateFields, f)
			}
		}
	}
	return updateFields
}

func patchInputFields(fields []fieldInfo, updateFields []fieldInfo) []fieldInfo {
	patchFields := make([]fieldInfo, 0)
	seen := make(map[string]struct{})
	for _, f := range fields {
		if f.Relation {
			continue
		}
		if f.Patch {
			patchFields = append(patchFields, f)
			seen[f.Name] = struct{}{}
		}
	}
	if len(patchFields) > 0 {
		return patchFields
	}
	for _, f := range updateFields {
		if _, ok := seen[f.Name]; ok {
			continue
		}
		patchFields = append(patchFields, f)
	}
	return patchFields
}
