package basemetadata

import (
	"reflect"
	"testing"
)

func TestSelectablePathNamesExcludeSensitiveAndNonResponseableFields(t *testing.T) {
	def := ResourceDefinition{
		Fields: map[string]FieldDefinition{
			"id":     {JSONName: "id", Selectable: true, Responseable: true},
			"secret": {JSONName: "secret", Selectable: true, Responseable: false},
			"token":  {JSONName: "token", Selectable: true, Responseable: true, Sensitive: true},
		},
		AllowedPaths: map[string]PathDefinition{
			"author": {Path: "author", Selectable: true},
		},
	}
	nested := map[string]ResourceDefinition{
		"author": {
			Fields: map[string]FieldDefinition{
				"email":    {JSONName: "email", Selectable: true, Responseable: true},
				"password": {JSONName: "password", Selectable: true, Responseable: true, Sensitive: true},
			},
		},
	}
	got := SelectablePathNames(def, nested)
	want := []string{"author.email", "id"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected selectable paths: got %#v want %#v", got, want)
	}
}
