package basemetadata

import "testing"

func TestPendingArtifactReferenceKeepsUUIDStringProjection(t *testing.T) {
	resource := WithPendingArtifactReference(BaseGlobalResource("Export", "exports", map[string]FieldDefinition{}), "artifact")
	field := resource.Fields["artifact_document_id"]
	if field.GoType != "string" || !field.Nullable {
		t.Fatalf("artifact document projection = goType %q nullable %v", field.GoType, field.Nullable)
	}
}
