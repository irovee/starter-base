package eav

import (
	"encoding/json"
	"testing"
)

func TestDecodeInputBooleanUsesNumericPersistence(t *testing.T) {
	group, rows, err := decodeInput(InputValue{Kind: KindBoolean, Value: json.RawMessage(`true`)})
	if err != nil {
		t.Fatal(err)
	}
	if group != "number" || len(rows) != 1 || rows[0]["value_type"] != "BOOLEAN" || rows[0]["value"] != 1 {
		t.Fatalf("group=%q rows=%#v", group, rows)
	}
}

func TestDecodeInputRejectsFractionalIntegerAndJSON(t *testing.T) {
	if _, _, err := decodeInput(InputValue{Kind: KindInteger, Value: json.RawMessage(`1.25`)}); err == nil {
		t.Fatal("expected fractional integer to be rejected")
	}
	if _, _, err := decodeInput(InputValue{Kind: "json", Value: json.RawMessage(`{"enabled":true}`)}); err == nil {
		t.Fatal("expected arbitrary JSON custom value to be rejected")
	}
}

func TestDecodeInputTemporalAndReferenceGroups(t *testing.T) {
	if group, rows, err := decodeInput(InputValue{Kind: KindDate, Value: json.RawMessage(`"2026-08-03"`)}); err != nil || group != "temporal" || rows[0]["date_value"] == nil {
		t.Fatalf("date group=%q rows=%v err=%v", group, rows, err)
	}
	if group, rows, err := decodeInput(InputValue{Kind: KindLookup, Value: json.RawMessage(`["0198b9cc-f5f5-7d0e-a9c2-1f66db353b5d"]`)}); err != nil || group != "reference" || rows[0]["option_id"] == nil {
		t.Fatalf("lookup group=%q rows=%v err=%v", group, rows, err)
	}
}

func TestWritableRegistryStatusScenarios(t *testing.T) {
	tests := []struct {
		name, status string
		want         bool
	}{
		{name: "positive published definition", status: "PUBLISHED", want: true},
		{name: "positive normalizes provider casing", status: " published ", want: true},
		{name: "negative draft definition", status: "DRAFT"},
		{name: "negative archived definition", status: "ARCHIVED"},
		{name: "negative inactive definition", status: "INACTIVE"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isWritableRegistryStatus(test.status); got != test.want {
				t.Fatalf("isWritableRegistryStatus(%q)=%v, want %v", test.status, got, test.want)
			}
		})
	}
}
