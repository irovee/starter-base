package metadata_test

import (
	"testing"

	. "github.com/irovee/starter-base/metadata"
)

func TestLegacyTenantFieldGrandfathered(t *testing.T) {
	ok := BaseResource("Session", "sessions", map[string]FieldDefinition{
		"tenant_id": LegacyTenantField(true),
		"name":      StringField("Name", "name", ""),
	})
	if err := Validate(ok); err != nil {
		t.Fatalf("grandfathered tenant_id must validate: %v", err)
	}
	// Partner stays banned even marked.
	badPartner := BaseResource("X", "x", map[string]FieldDefinition{
		"partner_id": FieldDefinition{Name: "PartnerID", JSONName: "partner_id", DBColumn: "partner_id", DataType: UUID, GoType: "string", LegacyTenant: true},
	})
	if err := Validate(badPartner); err == nil {
		t.Fatal("partner_id must stay banned even with the flag")
	}
	// Flag on a non-tenant name is rejected.
	misnamed := BaseResource("X", "x", map[string]FieldDefinition{
		"org_id": FieldDefinition{Name: "OrgID", JSONName: "org_id", DBColumn: "org_id", DataType: UUID, GoType: "string", LegacyTenant: true},
	})
	if err := Validate(misnamed); err == nil {
		t.Fatal("LegacyTenant on a non-tenant_id column must fail")
	}
	// Unmarked tenant_id still fails.
	plain := BaseResource("X", "x", map[string]FieldDefinition{
		"tenant_id": StringField("TenantID", "tenant_id", ""),
	})
	if err := Validate(plain); err == nil {
		t.Fatal("unmarked tenant_id must still fail")
	}
}

func TestLegacyCarryValidation(t *testing.T) {
	carried := func(name string) FieldDefinition {
		f := StringField("X", name, name)
		f.LegacyCarry = true
		return f
	}
	for _, name := range []string{"partner_ref", "tenant_slug", "tenant_resolution", "owner_tenant_id", "target_partner_id"} {
		r := BaseResource("R", "t", map[string]FieldDefinition{name: carried(name)})
		if err := Validate(r); err != nil {
			t.Fatalf("LegacyCarry %q must validate: %v", name, err)
		}
	}
	// Exact scope names fail closed even with the flag.
	for _, name := range []string{"partner_id", "tenant_id"} {
		r := BaseResource("R", "t", map[string]FieldDefinition{name: carried(name)})
		if err := Validate(r); err == nil {
			t.Fatalf("LegacyCarry %q must fail", name)
		}
	}
	// Unmarked substring names still fail.
	r := BaseResource("R", "t", map[string]FieldDefinition{
		"partner_ref": StringField("PartnerRef", "partner_ref", ""),
	})
	if err := Validate(r); err == nil {
		t.Fatal("unmarked partner_ref must still fail")
	}
}

func TestBytesAndVectorFieldsValidate(t *testing.T) {
	ok := BaseResource("Doc", "docs", map[string]FieldDefinition{
		"ciphertext": BytesField("Ciphertext", "ciphertext", false),
		"maybe_blob": BytesField("MaybeBlob", "maybe_blob", true),
		"embedding":  VectorField("Embedding", "embedding", false),
		"half":       VectorField("Half", "half", true),
	})
	if err := Validate(ok); err != nil {
		t.Fatalf("bytes/vector fields must validate: %v", err)
	}
}
