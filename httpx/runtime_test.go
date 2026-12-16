package httpx

import (
	"net/http"
	"testing"
	"time"
)

func TestNewRuntimeCarriesShutdownTimeout(t *testing.T) {
	timeout := 3 * time.Second
	runtime := NewRuntime(struct{}{}, ServerConfig{Addr: "127.0.0.1:0", ShutdownTimeout: timeout}, http.NewServeMux())
	if runtime == nil {
		t.Fatalf("runtime is nil")
	}
	if runtime.Server == nil {
		t.Fatalf("runtime server is nil")
	}
	if runtime.ShutdownTimeout != timeout {
		t.Fatalf("shutdown timeout = %s, want %s", runtime.ShutdownTimeout, timeout)
	}
}
