package httpx

import "testing"

func TestForbiddenFieldsFromCodesBuildsMessages(t *testing.T) {
	fields := ForbiddenFieldsFromCodes(map[string]string{
		"tenant_id": "tenant.body_tenant_forbidden",
		"id":        "validation.field_forbidden",
	}, func(field string, code string) string {
		if code == "tenant.body_tenant_forbidden" {
			return "tenant_id is not accepted in request body"
		}
		return field + " is not accepted"
	})
	if len(fields) != 2 {
		t.Fatalf("expected 2 forbidden fields, got %d", len(fields))
	}
	if fields["tenant_id"].Message != "tenant_id is not accepted in request body" {
		t.Fatalf("tenant_id message = %q", fields["tenant_id"].Message)
	}
	if fields["id"].Code != "validation.field_forbidden" {
		t.Fatalf("id code = %q", fields["id"].Code)
	}
}

func TestMergeValidationFieldCodesLaterWins(t *testing.T) {
	merged := MergeValidationFieldCodes(
		map[string]string{"status": "first", "priority": "priority.invalid"},
		map[string]string{"status": "second"},
	)
	if merged["status"] != "second" {
		t.Fatalf("status = %q, want second", merged["status"])
	}
	if merged["priority"] != "priority.invalid" {
		t.Fatalf("priority = %q", merged["priority"])
	}
}
