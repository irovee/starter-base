package errors

import "testing"

func TestRegistryContainsEveryStableCode(t *testing.T) {
	want := []string{
		CodeValidationFailed,
		CodeQueryInvalid,
		CodeQueryLimitExceeded,
		CodeRepositoryNotFound,
		CodeRepositoryConflict,
		CodeRepositoryDenied,
		CodeRepositorySchema,
		CodeRepositoryDown,
		CodeAuthUnauthorized,
		CodeAuthForbidden,
		CodeRateLimitExceeded,
		CodeInternalUnexpected,
	}
	got := CodeSet()
	for _, code := range want {
		if _, ok := got[code]; !ok {
			t.Fatalf("registry missing code %q", code)
		}
	}
	if len(got) != len(want) {
		t.Fatalf("registry has unexpected codes: %#v", got)
	}
}

func TestRegistryRejectsDuplicateCodes(t *testing.T) {
	if err := ValidateCodeDefinitions(Registry()); err != nil {
		t.Fatalf("ValidateCodeDefinitions() failed: %v", err)
	}
}

func TestValidateCodeDefinitionsRejectsInvalidCode(t *testing.T) {
	err := ValidateCodeDefinitions([]CodeDefinition{{
		Code:        "invalid",
		Category:    "test",
		Description: "invalid code",
	}})
	if err == nil {
		t.Fatal("expected invalid code to fail validation")
	}
}
