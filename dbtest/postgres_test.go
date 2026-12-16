package dbtest

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestDockerUnavailableRecognizesSocketPermissionDenial(t *testing.T) {
	err := errors.New("permission denied while trying to connect to the Docker API at unix:///var/run/docker.sock")
	if !dockerUnavailable(err) {
		t.Fatal("Docker socket permission denial was not classified as unavailable")
	}
}

func TestContainersRequired(t *testing.T) {
	previous, present := os.LookupEnv("TESTCONTAINERS_REQUIRED")
	t.Cleanup(func() {
		if present {
			_ = os.Setenv("TESTCONTAINERS_REQUIRED", previous)
			return
		}
		_ = os.Unsetenv("TESTCONTAINERS_REQUIRED")
	})
	if err := os.Setenv("TESTCONTAINERS_REQUIRED", "true"); err != nil {
		t.Fatal(err)
	}
	if !containersRequired() {
		t.Fatal("TESTCONTAINERS_REQUIRED=true was not honored")
	}
}

func TestValidateExternalAdminDSNRejectsNeonEvenWithRemoteOptIn(t *testing.T) {
	t.Setenv("DBTEST_ALLOW_REMOTE_ADMIN", "true")
	err := validateExternalAdminDSN("postgres://user:pass@ep-example-pooler.ap-south-1.aws.neon.tech/postgres?sslmode=require")
	if err == nil || !strings.Contains(err.Error(), "Neon") {
		t.Fatalf("validateExternalAdminDSN() error = %v, want Neon rejection", err)
	}
}

func TestValidateExternalAdminDSNAllowsLocalhost(t *testing.T) {
	t.Setenv("DBTEST_ALLOW_REMOTE_ADMIN", "")
	if err := validateExternalAdminDSN("postgres://test:test@127.0.0.1:55432/postgres?sslmode=disable"); err != nil {
		t.Fatalf("validateExternalAdminDSN() error = %v", err)
	}
}

func TestValidateExternalAdminDSNRequiresRemoteOptIn(t *testing.T) {
	t.Setenv("DBTEST_ALLOW_REMOTE_ADMIN", "")
	err := validateExternalAdminDSN("postgres://test:test@postgres.test.internal/postgres?sslmode=require")
	if err == nil || !strings.Contains(err.Error(), "DBTEST_ALLOW_REMOTE_ADMIN") {
		t.Fatalf("validateExternalAdminDSN() error = %v, want remote opt-in rejection", err)
	}
}
