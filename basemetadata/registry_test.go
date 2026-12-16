package basemetadata

import "testing"

func TestRegistryRegistersResourcesInStableOrder(t *testing.T) {
	registry, err := NewRegistry(
		validResourceDefinition(func(def *ResourceDefinition) { def.Name = "zeta" }),
		validResourceDefinition(func(def *ResourceDefinition) { def.Name = "alpha" }),
	)
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	resources := registry.Resources()
	if len(resources) != 2 || resources[0].Name != "alpha" || resources[1].Name != "zeta" {
		t.Fatalf("unexpected resource order: %#v", resources)
	}
	if _, ok := registry.Get("alpha"); !ok {
		t.Fatal("expected alpha resource")
	}
}

func TestRegistryRejectsDuplicateResources(t *testing.T) {
	_, err := NewRegistry(validResourceDefinition(), validResourceDefinition())
	if err == nil {
		t.Fatal("expected duplicate resource error")
	}
}

func TestMustRegistryPanicsOnInvalidResource(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic")
		}
	}()
	_ = MustRegistry(ResourceDefinition{Name: "Broken"})
}
