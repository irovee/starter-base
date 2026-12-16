package httpx

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/validator/v10"
	"github.com/irovee/starter-base/basemetadata"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/shopspring/decimal"
)

// DefaultMaxJSONBodyBytes is the default request JSON body limit used by base
// bind helpers.
const DefaultMaxJSONBodyBytes int64 = 1 << 20

var configuredMaxJSONBodyBytes atomic.Int64

func init() {
	configuredMaxJSONBodyBytes.Store(DefaultMaxJSONBodyBytes)
}

// BindOptions controls strict JSON binding behavior.
//
// Security:
//   - MaxBodyBytes protects handlers from oversized request bodies.
//   - ResourceDefinition and Operation allow metadata-level request validation
//     before service logic runs.
//
// AI-MAINTENANCE-NOTE:
// Keep binding strict. Do not accept unknown JSON fields, alternate field names,
// or multiple undocumented request shapes without an explicit API contract.
type BindOptions struct {
	MaxBodyBytes         int64
	ResourceDefinition   basemetadata.ResourceDefinition
	Operation            RequestOperation
	ForbiddenFields      map[string]ForbiddenJSONField
	UnknownFieldCode     string
	UnknownFieldMessage  string
	ValidationCodeByTag  map[string]string
	ValidationFieldCodes map[string]string
	InvalidFormatCode    string
	InvalidFormatMessage string
}

// ForbiddenJSONField describes a client-supplied JSON field that must never be
// accepted by the API contract.
//
// Architecture role:
//   - Keeps tenant, audit, identity, and immutable server-owned fields out of
//     module request bodies.
//   - Allows modules to keep stable domain error codes while base owns request
//     parsing and validation.
type ForbiddenJSONField struct {
	Code    string
	Message string
}

// BindJSON binds JSON and returns a rich validation error when possible.
func BindJSON(c *gin.Context, dst any) error {
	_, err := BindJSONBodyWithOptions(c, dst, BindOptions{})
	return err
}

// BindJSONBody binds JSON and returns the raw request body for callers that need field-level inspection.
func BindJSONBody(c *gin.Context, dst any) ([]byte, error) {
	return BindJSONBodyWithOptions(c, dst, BindOptions{})
}

// BindJSONWithOptions binds JSON using opts.
func BindJSONWithOptions(c *gin.Context, dst any, opts BindOptions) error {
	_, err := BindJSONBodyWithOptions(c, dst, opts)
	return err
}

// BindJSONBodyWithOptions binds JSON using opts and returns the raw request
// body for callers that need field-level inspection.
//
// Validation order:
//   - Enforce body size.
//   - Reject unknown JSON fields and multiple JSON documents.
//   - Reject nulls for non-nullable request fields.
//   - Validate decimal shape and metadata operation rules.
//   - Delegate final struct validation to Gin/validator.
//
// Extension:
//   - Add new request validation here only when it is transport-level and common
//     to all modules. Business validation belongs in use cases.
func BindJSONBodyWithOptions(c *gin.Context, dst any, opts BindOptions) ([]byte, error) {
	raw, err := readJSONBody(c.Request, maxBodyBytes(opts))
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err := validateRequestKeys(raw, dst, opts); err != nil {
			return nil, err
		}
		if err := validateStrictJSON(raw, dst); err != nil {
			return nil, err
		}
		if err := validateNullFields(raw, dst); err != nil {
			return nil, err
		}
		if err := validateDecimalFields(raw, dst); err != nil {
			return nil, err
		}
		if err := validateMetadataRequest(raw, opts); err != nil {
			return nil, err
		}
	}
	c.Request.Body = io.NopCloser(bytes.NewBuffer(raw))
	if err := c.ShouldBindJSON(dst); err != nil {
		return nil, mapCodedBindError(BindError(dst, err), opts)
	}
	return raw, nil
}

func maxBodyBytes(opts BindOptions) int64 {
	if opts.MaxBodyBytes > 0 {
		return opts.MaxBodyBytes
	}
	return ConfiguredMaxJSONBodyBytes()
}

// SetDefaultMaxBodyBytes sets the process default JSON body limit used when a
// resource does not provide an explicit BindOptions.MaxBodyBytes value.
func SetDefaultMaxBodyBytes(maxBytes int64) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxJSONBodyBytes
	}
	configuredMaxJSONBodyBytes.Store(maxBytes)
}

// ConfiguredMaxJSONBodyBytes returns the process default JSON body limit.
func ConfiguredMaxJSONBodyBytes() int64 {
	maxBytes := configuredMaxJSONBodyBytes.Load()
	if maxBytes <= 0 {
		return DefaultMaxJSONBodyBytes
	}
	return maxBytes
}

func readJSONBody(req *http.Request, maxBytes int64) ([]byte, error) {
	if req == nil || req.Body == nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "request body is required", nil)
	}
	if maxBytes > 0 && req.ContentLength > maxBytes {
		return nil, baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeRequestBodyTooLarge, "request body too large", nil)
	}
	reader := req.Body
	if maxBytes > 0 {
		raw, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
		if err != nil {
			return nil, baseerrors.New(baseerrors.KindValidation, "invalid json body", err)
		}
		if int64(len(raw)) > maxBytes {
			return nil, baseerrors.NewWithCode(baseerrors.KindValidation, baseerrors.CodeRequestBodyTooLarge, "request body too large", nil)
		}
		return raw, nil
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, baseerrors.New(baseerrors.KindValidation, "invalid json body", err)
	}
	return raw, nil
}

func validateStrictJSON(raw []byte, dst any) error {
	if dst == nil {
		return nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return BindError(dst, err)
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return baseerrors.New(baseerrors.KindValidation, "invalid json body", nil)
	}
	return nil
}

func validateRequestKeys(raw []byte, dst any, opts BindOptions) error {
	if len(opts.ForbiddenFields) == 0 && opts.UnknownFieldCode == "" {
		return nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return codedBindError(opts.InvalidFormatCode, opts.InvalidFormatMessage, "invalid json body")
	}
	allowed := requestJSONFields(dst)
	for key := range payload {
		if field, ok := opts.ForbiddenFields[key]; ok {
			return codedBindError(field.Code, field.Message, key+" is not accepted")
		}
		if opts.UnknownFieldCode != "" {
			if _, ok := allowed[key]; !ok {
				return codedBindError(opts.UnknownFieldCode, opts.UnknownFieldMessage, "unknown field: "+key)
			}
		}
	}
	return nil
}

func requestJSONFields(dst any) map[string]struct{} {
	fields := map[string]struct{}{}
	if dst == nil {
		return fields
	}
	rt := reflect.TypeOf(dst)
	for rt.Kind() == reflect.Ptr {
		rt = rt.Elem()
	}
	if rt.Kind() != reflect.Struct {
		return fields
	}
	for i := 0; i < rt.NumField(); i++ {
		name := jsonTagName(rt.Field(i))
		if name != "" {
			fields[name] = struct{}{}
		}
	}
	return fields
}

func mapCodedBindError(err error, opts BindOptions) error {
	var validationErr *baseerrors.ValidationErrors
	if errors.As(err, &validationErr) {
		code := opts.InvalidFormatCode
		if code == "" {
			code = baseerrors.CodeValidationFailed
		}
		for _, field := range validationErr.Fields {
			if tagCode := opts.ValidationCodeByTag[field.Tag]; tagCode != "" {
				code = tagCode
			}
			if fieldCode := opts.ValidationFieldCodes[field.Field]; fieldCode != "" {
				code = fieldCode
			}
			break
		}
		return baseerrors.NewWithCode(baseerrors.KindValidation, code, validationErr.Message, nil)
	}
	if opts.InvalidFormatCode != "" || opts.InvalidFormatMessage != "" {
		return codedBindError(opts.InvalidFormatCode, opts.InvalidFormatMessage, "invalid json body")
	}
	return err
}

func codedBindError(code string, message string, fallback string) error {
	if code == "" {
		code = baseerrors.CodeValidationFailed
	}
	if message == "" {
		message = fallback
	}
	return baseerrors.NewWithCode(baseerrors.KindValidation, code, message, nil)
}

// BindError converts Gin/validator errors into base ValidationErrors.
//
// API contract:
//   - Callers receive structured field errors that response.Error can expose in
//     the stable validation envelope.
//   - Internal decoder details remain attached as causes, not as client-facing
//     message contracts.
func BindError(dst any, err error) error {
	var validationErrs validator.ValidationErrors
	if errors.As(err, &validationErrs) {
		fields := make([]baseerrors.FieldError, 0, len(validationErrs))
		for _, fe := range validationErrs {
			fieldName := jsonFieldName(dst, fe.StructField())
			fields = append(fields, baseerrors.FieldError{
				Field:   fieldName,
				Tag:     fe.Tag(),
				Message: validationMessage(fieldName, fe.Tag()),
			})
		}
		return baseerrors.NewValidationErrors("validation failed", fields)
	}
	return baseerrors.New(baseerrors.KindValidation, "invalid json body", err)
}

func validateNullFields(raw []byte, dst any) error {
	if dst == nil {
		return nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	if len(payload) == 0 {
		return nil
	}
	fieldMap := nonNullableJSONFieldMap(dst)
	if len(fieldMap) == 0 {
		return nil
	}
	var fields []baseerrors.FieldError
	for jsonName, fieldName := range fieldMap {
		val, ok := payload[jsonName]
		if !ok || !bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
			continue
		}
		fields = append(fields, baseerrors.FieldError{
			Field:   jsonFieldName(dst, fieldName),
			Tag:     "nonnull",
			Message: jsonFieldName(dst, fieldName) + " cannot be null",
		})
	}
	if len(fields) > 0 {
		return baseerrors.NewValidationErrors("validation failed", fields)
	}
	return nil
}

func validateDecimalFields(raw []byte, dst any) error {
	if dst == nil {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}
	fieldMap := decimalFieldMap(dst)
	if len(fieldMap) == 0 {
		return nil
	}
	var fields []baseerrors.FieldError
	for jsonName, fieldName := range fieldMap {
		val, ok := payload[jsonName]
		if !ok {
			continue
		}
		str, ok := val.(string)
		if ok && strings.TrimSpace(str) == "" {
			fields = append(fields, baseerrors.FieldError{
				Field:   jsonFieldName(dst, fieldName),
				Tag:     "decimal",
				Message: "must be a decimal value",
			})
		}
	}
	if len(fields) > 0 {
		return baseerrors.NewValidationErrors("validation failed", fields)
	}
	return nil
}

func nonNullableJSONFieldMap(dst any) map[string]string {
	result := map[string]string{}
	rt := reflect.TypeOf(dst)
	for rt.Kind() == reflect.Ptr {
		rt = rt.Elem()
	}
	if rt.Kind() != reflect.Struct {
		return result
	}
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if f.Anonymous {
			continue
		}
		if isNullableType(f.Type) {
			continue
		}
		jsonName := jsonTagName(f)
		if jsonName == "" {
			continue
		}
		result[jsonName] = f.Name
	}
	return result
}

func isNullableType(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Ptr, reflect.Slice:
		return true
	default:
		return false
	}
}

func decimalFieldMap(dst any) map[string]string {
	result := map[string]string{}
	rt := reflect.TypeOf(dst)
	for rt.Kind() == reflect.Ptr {
		rt = rt.Elem()
	}
	if rt.Kind() != reflect.Struct {
		return result
	}
	decimalType := reflect.TypeOf(decimal.Decimal{})
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		if f.Anonymous {
			continue
		}
		ft := f.Type
		isDecimal := ft == decimalType || (ft.Kind() == reflect.Ptr && ft.Elem() == decimalType)
		if !isDecimal {
			continue
		}
		jsonName := jsonTagName(f)
		result[jsonName] = f.Name
	}
	return result
}

func jsonTagName(f reflect.StructField) string {
	jsonTag := f.Tag.Get("json")
	if jsonTag == "-" {
		return ""
	}
	jsonName := strings.Split(jsonTag, ",")[0]
	if jsonName == "" {
		jsonName = f.Name
	}
	return jsonName
}

func jsonFieldName(dst any, fieldName string) string {
	if dst == nil || fieldName == "" {
		return fieldName
	}
	rt := reflect.TypeOf(dst)
	for rt.Kind() == reflect.Ptr {
		rt = rt.Elem()
	}
	if rt.Kind() != reflect.Struct {
		return fieldName
	}
	if field, ok := rt.FieldByName(fieldName); ok {
		jsonTag := field.Tag.Get("json")
		if jsonTag != "" && jsonTag != "-" {
			name := strings.Split(jsonTag, ",")[0]
			if name != "" {
				return name
			}
		}
	}
	return toSnakeCase(fieldName)
}

func validationMessage(fieldName string, tag string) string {
	if fieldName == "" {
		fieldName = "field"
	}
	switch tag {
	case "required":
		return fieldName + " is required"
	default:
		return fieldName + " is invalid"
	}
}

func toSnakeCase(s string) string {
	if s == "" {
		return s
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
		}
		b.WriteRune(r)
	}
	return strings.ToLower(b.String())
}
