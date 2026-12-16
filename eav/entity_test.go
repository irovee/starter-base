package eav

import "testing"

func TestTypedValueTableNames(t *testing.T) {
	tables := TypedValueTableNames("crm_accounts")
	if tables.Text != "crm_accounts_custom_text_values" ||
		tables.Number != "crm_accounts_custom_number_values" ||
		tables.Temporal != "crm_accounts_custom_temporal_values" ||
		tables.Reference != "crm_accounts_custom_reference_values" {
		t.Fatalf("unexpected table names: %#v", tables)
	}
}
