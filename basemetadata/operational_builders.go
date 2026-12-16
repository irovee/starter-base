package basemetadata

import (
	"fmt"
	"strings"
)

var asyncOperationTransitions = map[string]map[string]bool{
	"requested": {"running": true, "cancelled": true, "failed": true},
	"running":   {"succeeded": true, "failed": true, "cancelled": true},
}

// WithAsyncOperation adds the Base metadata shape to a module-owned typed
// operation aggregate. It does not change table ownership or create a global
// operations table.
func WithAsyncOperation(resource ResourceDefinition) ResourceDefinition {
	return WithAsyncOperationLifecycle(resource, "status", map[string]string{
		"requested": "requested", "running": "running", "succeeded": "succeeded", "failed": "failed", "cancelled": "cancelled",
	})
}

// WithAsyncOperationLifecycle adds the common operation fields while allowing
// a module to retain one authoritative domain status column. Every domain
// status must map to one Base lifecycle category; no parallel status is added.
func WithAsyncOperationLifecycle(resource ResourceDefinition, statusField string, stateMapping map[string]string) ResourceDefinition {
	fields := map[string]FieldDefinition{
		"operation_type":            StringField("OperationType", "operation_type", "size:80;not null;index", true, true, true, true, true),
		"status":                    EnumField("Status", "status", "AsyncOperationStatus", "size:24;not null;default:requested;index", []string{"requested", "running", "succeeded", "failed", "cancelled"}, false, false, true, true, true),
		"expected_version":          LongField("ExpectedVersion", "expected_version", "not null;default:0", true, true, false, false),
		"row_version":               LongField("RowVersion", "row_version", "not null;default:0", false, true, false, false),
		"base_job_id":               NullableUUIDField("BaseJobID", "base_job_id", "index", false, true, true, false),
		"base_job_run_id":           NullableUUIDField("BaseJobRunID", "base_job_run_id", "index", false, true, true, false),
		"correlation_id":            StringField("CorrelationID", "correlation_id", "size:128;not null;index", true, true, true, true, true),
		"idempotency_key":           StringField("IdempotencyKey", "idempotency_key", "size:160;not null;index", true, true, true, true, false),
		"requested_at":              DateTimeField("RequestedAt", "requested_at", "not null;index", false, false, true, true, true, true),
		"started_at":                DateTimeField("StartedAt", "started_at", "index", true, false, true, true, true, true),
		"completed_at":              DateTimeField("CompletedAt", "completed_at", "index", true, false, true, true, true, true),
		"failed_at":                 DateTimeField("FailedAt", "failed_at", "index", true, false, true, true, true, true),
		"cancelled_at":              DateTimeField("CancelledAt", "cancelled_at", "index", true, false, true, true, true, true),
		"artifact_document_id":      NullableUUIDField("ArtifactDocumentID", "artifact_document_id", "index", false, true, true, false),
		"error_code":                NullableStringField("ErrorCode", "error_code", "size:80", false, false, true, true, true),
		"error_reference":           NullableStringField("ErrorReference", "error_reference", "size:240", false, false, true, true, false),
		"cancellation_requested_at": DateTimeField("CancellationRequestedAt", "cancellation_requested_at", "", true, false, true, true, true, true),
		"retry_of_operation_id":     NullableUUIDField("RetryOfOperationID", "retry_of_operation_id", "index", false, true, true, false),
	}
	for key, field := range fields {
		if _, exists := resource.Fields[key]; !exists {
			resource.Fields[key] = field
		}
	}
	uniqueIndex := "uniq_" + resource.TableName + "_operation_idempotency"
	scopeColumn := strings.TrimSpace(scopeColumnName(resource))
	keys := []string{"operation_type", "idempotency_key"}
	if scopeColumn != "" {
		keys = append([]string{scopeColumn}, keys...)
	}
	for priority, key := range keys {
		field, exists := resource.Fields[key]
		if exists && !strings.Contains(field.GORMOptions, "uniqueIndex:"+uniqueIndex) {
			field.GORMOptions = strings.Trim(field.GORMOptions+fmt.Sprintf(";uniqueIndex:%s,priority:%d", uniqueIndex, priority+1), ";")
			resource.Fields[key] = field
		}
	}
	resource.AsyncOperation = &AsyncOperationDefinition{StatusField: statusField, VersionField: "row_version", StateMapping: cloneStateMapping(stateMapping)}
	resource = AsCommandControlled(resource)
	return resource
}

func cloneStateMapping(mapping map[string]string) map[string]string {
	cloned := make(map[string]string, len(mapping))
	for state, category := range mapping {
		cloned[strings.TrimSpace(state)] = strings.TrimSpace(category)
	}
	return cloned
}

// scopeColumnName returns the owning-scope column for a resource, or "" when
// the resource is not scope-bound. Tenant deployments bind this to tenant_id
// through the enterprise tenant decorators.
func scopeColumnName(resource ResourceDefinition) string {
	if resource.Tenant == nil || !resource.Tenant.Enabled {
		return ""
	}
	return resource.Tenant.Column
}

func ValidateAsyncOperationTransition(from, to string) error {
	from, to = strings.TrimSpace(from), strings.TrimSpace(to)
	if from == to || !asyncOperationTransitions[from][to] {
		return fmt.Errorf("invalid async operation transition %q -> %q", from, to)
	}
	return nil
}

// ArtifactReferenceFields returns a reusable field group. Exactly one of the
// document and object references must be populated by the owning workflow.
func ArtifactReferenceFields(prefix string) map[string]FieldDefinition {
	prefix = strings.TrimSpace(prefix)
	if prefix != "" && !strings.HasSuffix(prefix, "_") {
		prefix += "_"
	}
	name := func(value string) string { return prefix + value }
	return map[string]FieldDefinition{
		name("document_id"):              NullableUUIDField("ArtifactDocumentID", name("document_id"), "index", true, true, true, false),
		name("object_reference"):         NullableStringField("ArtifactObjectReference", name("object_reference"), "size:512", false, true, true, true, false),
		name("sha256"):                   StringField("ArtifactSHA256", name("sha256"), "size:64;not null", true, true, true, true, false),
		name("size_bytes"):               LongField("ArtifactSizeBytes", name("size_bytes"), "not null", true, true, false, false),
		name("media_type"):               StringField("ArtifactMediaType", name("media_type"), "size:160;not null", true, true, true, true, false),
		name("source_version"):           StringField("ArtifactSourceVersion", name("source_version"), "size:160;not null", true, true, true, true, false),
		name("retention_status"):         EnumField("ArtifactRetentionStatus", name("retention_status"), "ArtifactRetentionStatus", "size:24;not null;index", []string{"active", "retained", "expired", "legal_hold", "purged"}, true, true, true, true, true),
		name("encryption_key_reference"): NullableStringField("ArtifactEncryptionKeyReference", name("encryption_key_reference"), "size:240", false, true, true, false, false),
		name("signing_key_reference"):    NullableStringField("ArtifactSigningKeyReference", name("signing_key_reference"), "size:240", false, true, true, false, false),
	}
}

// WithPendingArtifactReference adds artifact fields suitable for an operation
// that has no artifact until successful completion. The owning terminal command
// must call ValidateArtifactReference before persisting success.
func WithPendingArtifactReference(resource ResourceDefinition, prefix string) ResourceDefinition {
	for key, field := range ArtifactReferenceFields(prefix) {
		field.Required = false
		field.Nullable = true
		// UUID metadata uses the repository-wide string projection. Do not
		// replace it with uuid.UUID here: generated DTO/entity import inference
		// and tenant/reference mappers intentionally share the string contract.
		if field.DataType != UUID && field.DataType != REFERENCE {
			field.GoType = DefaultGoType(field.DataType, true)
		}
		field.Requestable = false
		field.Creatable = false
		field.Updatable = false
		field.Patchable = false
		field.GORMOptions = strings.ReplaceAll(field.GORMOptions, "not null", "")
		field.GORMOptions = strings.Trim(strings.ReplaceAll(field.GORMOptions, ";;", ";"), ";")
		if _, exists := resource.Fields[key]; !exists {
			resource.Fields[key] = field
		}
	}
	return resource
}

func ValidateArtifactReference(documentID, objectReference, checksum string, sizeBytes int64, mediaType, sourceVersion string) error {
	if (strings.TrimSpace(documentID) == "") == (strings.TrimSpace(objectReference) == "") {
		return fmt.Errorf("exactly one artifact document id or object reference is required")
	}
	if len(checksum) != 64 {
		return fmt.Errorf("artifact SHA-256 must contain 64 hexadecimal characters")
	}
	for _, character := range checksum {
		if !strings.ContainsRune("0123456789abcdef", character) {
			return fmt.Errorf("artifact SHA-256 must be lowercase hexadecimal")
		}
	}
	if sizeBytes < 0 || strings.TrimSpace(mediaType) == "" || strings.TrimSpace(sourceVersion) == "" {
		return fmt.Errorf("artifact size must be non-negative and media type/source version are required")
	}
	return nil
}

// AsEvidence creates an immutable evidence contract with explicit
// correction-by-supersession and retention/legal-hold references.
func AsEvidence(resource ResourceDefinition) ResourceDefinition {
	return AsEvidenceWithSource(resource, UUIDField("SourceEventID", "source_event_id", "not null", true, true, true, true, false))
}

// AsEvidenceWithSource permits exact external/provider event identifiers while
// retaining the same immutable evidence policy. The source field must be
// required and bounded by its field definition.
func AsEvidenceWithSource(resource ResourceDefinition, source FieldDefinition) ResourceDefinition {
	uniqueIndex := "ux_" + resource.TableName + "_source_event"
	source.GORMOptions = strings.Trim(strings.TrimSpace(source.GORMOptions)+";index;uniqueIndex:"+uniqueIndex+",priority:2", ";")
	fields := map[string]FieldDefinition{
		"source_event_id":      source,
		"content_hash":         StringField("ContentHash", "content_hash", "size:64;not null;index", true, true, true, true, false),
		"supersedes_record_id": NullableUUIDField("SupersedesRecordID", "supersedes_record_id", "index", true, true, true, false),
		"retention_reference":  StringField("RetentionReference", "retention_reference", "size:160;not null", true, true, true, true, false),
		"legal_hold_reference": NullableStringField("LegalHoldReference", "legal_hold_reference", "size:160;index", false, true, true, true, false),
	}
	for key, field := range fields {
		if _, exists := resource.Fields[key]; !exists {
			resource.Fields[key] = field
		}
	}
	resource = AsAppendOnly(resource)
	if column := strings.TrimSpace(scopeColumnName(resource)); column != "" {
		if scoped, exists := resource.Fields[column]; exists {
			scoped.GORMOptions += ";uniqueIndex:" + uniqueIndex + ",priority:1"
			resource.Fields[column] = scoped
		}
	}
	delete(resource.Fields, "deleted_at")
	resource.DeleteDisabled = true
	resource.SoftDelete = nil
	resource.Evidence = &EvidenceDefinition{SourceEventField: "source_event_id", SourceEventType: source.DataType, ContentHashField: "content_hash", SupersedesField: "supersedes_record_id"}
	return resource
}
