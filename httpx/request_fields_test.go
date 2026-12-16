package httpx

import "testing"

func TestPatchFieldsFromDTOReturnsOnlyNonNilPointerFields(t *testing.T) {
	type patchRequest struct {
		Name   *string `json:"name"`
		Count  *int    `json:"count,omitempty"`
		Hidden *string `json:"-"`
		Plain  string  `json:"plain"`
	}
	name := "demo"
	count := 3
	req := patchRequest{
		Name:  &name,
		Count: &count,
	}

	fields := PatchFieldsFromDTO(req)
	if len(fields) != 2 {
		t.Fatalf("expected 2 fields, got %d: %#v", len(fields), fields)
	}
	if fields["name"] != name {
		t.Fatalf("name = %#v, want %q", fields["name"], name)
	}
	if fields["count"] != count {
		t.Fatalf("count = %#v, want %d", fields["count"], count)
	}
	if _, ok := fields["plain"]; ok {
		t.Fatal("plain field must not be included")
	}
	if _, ok := fields["-"]; ok {
		t.Fatal("hidden field must not be included")
	}
}

func TestPatchFieldsFromDTOHandlesNilPointerAndNonStruct(t *testing.T) {
	type patchRequest struct {
		Name *string `json:"name"`
	}
	var req *patchRequest
	if got := PatchFieldsFromDTO(req); len(got) != 0 {
		t.Fatalf("nil pointer result = %#v, want empty map", got)
	}
	if got := PatchFieldsFromDTO("not-a-struct"); len(got) != 0 {
		t.Fatalf("non-struct result = %#v, want empty map", got)
	}
}
