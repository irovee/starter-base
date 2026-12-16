package postgres

import (
	"testing"
)

func TestCommandIDIsStableAndTenantScoped(t *testing.T) {
	tenantA := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398a"
	tenantB := "01890f8e-7b6d-7cc0-88c4-dc0c0c07398b"
	first := commandID(tenantA, "event-1")
	if first == "" || first != commandID(tenantA, "event-1") {
		t.Fatal("command ID must be stable")
	}
	if first == commandID(tenantB, "event-1") {
		t.Fatal("command ID must be tenant scoped")
	}
}
