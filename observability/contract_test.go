package observability

import "testing"

func TestRequiredFieldContractsAreStable(t *testing.T) {
	assertContainsAll(t, RequiredDBTransactionFields(), FieldOutcome, FieldRetries, FieldDuration)
	assertContainsAll(t, RequiredHTTPFields(), FieldRequestID, FieldMethod, FieldPath, FieldStatus, FieldDuration)
	assertContainsAll(t, RequiredRepositoryFields(), FieldOperation, FieldDuration, FieldModel)
}

func assertContainsAll(t *testing.T, values []string, want ...string) {
	t.Helper()
	seen := map[string]struct{}{}
	for _, value := range values {
		seen[value] = struct{}{}
	}
	for _, value := range want {
		if _, ok := seen[value]; !ok {
			t.Fatalf("missing required field %q in %#v", value, values)
		}
	}
}
