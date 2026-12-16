package httpx

import "github.com/gin-gonic/gin"

// BindStrictJSONRequest binds JSON through the standard strict request policy
// used by authored workflow-style CRUD handlers.
func BindStrictJSONRequest(c *gin.Context, dst any, forbidden map[string]string, fieldCodes ...map[string]string) bool {
	if err := BindJSONWithOptions(c, dst, BindOptions{
		ForbiddenFields: ForbiddenFieldsFromCodes(forbidden, func(field string, code string) string {
			if code == "tenant.body_tenant_forbidden" {
				return "tenant_id is not accepted in request body"
			}
			return field + " is not accepted"
		}),
		UnknownFieldCode:     "validation.unknown_field",
		InvalidFormatCode:    "validation.invalid_format",
		InvalidFormatMessage: "invalid json body",
		ValidationCodeByTag: map[string]string{
			"required": "validation.required",
			"oneof":    "validation.invalid_enum",
		},
		ValidationFieldCodes: MergeValidationFieldCodes(fieldCodes...),
	}); err != nil {
		WriteError(c, err, nil)
		return false
	}
	return true
}
