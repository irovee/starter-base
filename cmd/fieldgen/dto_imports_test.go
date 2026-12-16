package main

import "testing"

func TestCollectDTOImportsIsDeterministic(t *testing.T) {
	fields := []fieldInfo{{GoType: "tenant.ID"}, {GoType: "decimal.Decimal"}}
	want := []string{"github.com/irovee/starter-base/tenant", "github.com/shopspring/decimal"}
	for attempt := 0; attempt < 20; attempt++ {
		got := collectDTOImports(fields)
		if len(got) != len(want) {
			t.Fatalf("imports = %#v", got)
		}
		for index := range want {
			if got[index] != want[index] {
				t.Fatalf("attempt %d imports = %#v, want %#v", attempt, got, want)
			}
		}
	}
}
