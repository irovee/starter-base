package hostpolicy

import "testing"

func TestReservedCustomerLabels(t *testing.T) {
	for _, value := range []string{"admin", " ADMIN ", "app", "console", "partners", "api", "site", "main", " MAIN ", "webmail", " WEBMAIL ", "www"} {
		if !IsReservedCustomerLabel(value) {
			t.Fatalf("%q must be reserved", value)
		}
	}
	for _, value := range []string{"greenfield", "admin-school", "school-admin", "main-school", "school-webmail"} {
		if IsReservedCustomerLabel(value) {
			t.Fatalf("%q must remain available", value)
		}
	}
	labels := ReservedCustomerLabels()
	labels[0] = "changed"
	if !IsReservedCustomerLabel("admin") {
		t.Fatal("returned labels must not mutate policy")
	}
}
