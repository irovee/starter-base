package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/irovee/starter-base/config"
)

func write(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return p
}

func TestRegistryValidatesPrefixShape(t *testing.T) {
	p := write(t, "registry.yaml", "modules:\n  - name: crm\n    prefix: /crm/v1\n    schema: crm\n")
	if _, err := config.LoadRegistry(p); err != nil {
		t.Fatalf("valid registry must pass: %v", err)
	}
	bad := []string{
		"modules:\n  - name: crm\n    prefix: /v1/crm\n    schema: crm\n",
		"modules:\n  - name: crm\n    prefix: /crm/v1\n    schema: other\n",
		"modules:\n  - name: crm\n    prefix: /crm/v1\n    schema: crm\n  - name: crm\n    prefix: /crm/v1\n    schema: crm\n",
	}
	for i, b := range bad {
		if _, err := config.LoadRegistry(write(t, "r.yaml", b)); err == nil {
			t.Fatalf("bad registry %d must fail", i)
		}
	}
}

func TestRelayValidatesModesAndPairs(t *testing.T) {
	p := write(t, "relay.yaml", "mode: inline-joint\npairs:\n  - [sales, inventory]\napprovals:\n  - useCase: sales.checkout.place\n    schemas: [sales, inventory]\n")
	if _, err := config.LoadRelay(p); err != nil {
		t.Fatalf("valid relay must pass: %v", err)
	}
	if _, err := config.LoadRelay(write(t, "r.yaml", "mode: inline-magic\n")); err == nil {
		t.Fatal("unknown mode must fail")
	}
	if _, err := config.LoadRelay(write(t, "r.yaml", "mode: inline-joint\npairs:\n  - [sales]\n")); err == nil {
		t.Fatal("single-schema pair must fail")
	}
}

func TestEventsValidatesCatalog(t *testing.T) {
	p := write(t, "events.yaml", "events:\n  - type: sales.order.placed\n    producer: sales\n    consumers:\n      inventory: inventory.reserve\n    saga:\n      version: 1\n      steps:\n        - key: reserve\n          handler: inventory.reserve\n          compensate: inventory.release\n")
	if _, err := config.LoadEvents(p); err != nil {
		t.Fatalf("valid events must pass: %v", err)
	}
	if _, err := config.LoadEvents(write(t, "e.yaml", "events:\n  - type: sales.order.placed\n    producer: sales\n")); err == nil {
		t.Fatal("event without consumers must fail")
	}
	if _, err := config.LoadEvents(write(t, "e.yaml", "events:\n  - type: t\n    producer: p\n    consumers:\n      c: h\n    saga:\n      version: 1\n      steps:\n        - key: k\n          handler: h\n")); err == nil {
		t.Fatal("saga step without compensate must fail")
	}
}
