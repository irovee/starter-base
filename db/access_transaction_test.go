package db

import (
	"context"
	"testing"
)

func TestAccessTransactionManagerAppliesSettingsAndPropagatesTransaction(t *testing.T) {
	manager := NewAccessTransactionManager(openSpecCheckedRepositoryDryRunDB(t))
	settings := map[string]string{
		"app.tenant_id":             "01989e00-0000-7000-8000-000000000001",
		"app.principal_id":          "01989e00-0000-7000-8000-000000000002",
		"app.permission":            "finance.book.read",
		"app.authorization_version": "1",
		"app.hierarchy_version":     "1",
		"app.access_grants":         "[]",
	}
	called := false
	err := manager.WithinAccessTransaction(context.Background(), settings, func(ctx context.Context) error {
		called = true
		if _, ok := GORMTxFromContext(ctx); !ok {
			t.Fatal("expected repository transaction in callback context")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("within access transaction: %v", err)
	}
	if !called {
		t.Fatal("expected callback")
	}
}

func TestAccessTransactionManagerRejectsIncompleteSettings(t *testing.T) {
	manager := NewAccessTransactionManager(openSpecCheckedRepositoryDryRunDB(t))
	err := manager.WithinAccessTransaction(context.Background(), map[string]string{}, func(context.Context) error { return nil })
	if err == nil {
		t.Fatal("expected incomplete access settings error")
	}
}
