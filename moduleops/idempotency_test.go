package moduleops

import (
	"testing"
	"time"
)

func TestIdempotencyRequestValidate(t *testing.T) {
	now := time.Now().UTC()
	valid := IdempotencyRequest{
		Operation:   "invoice.create",
		Key:         "request-1",
		RequestHash: "sha256:abc",
		ExpiresAt:   now.Add(time.Hour),
	}
	if err := valid.Validate(now); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	tests := []struct {
		name   string
		mutate func(*IdempotencyRequest)
	}{
		{name: "operation", mutate: func(request *IdempotencyRequest) { request.Operation = "" }},
		{name: "key", mutate: func(request *IdempotencyRequest) { request.Key = "" }},
		{name: "hash", mutate: func(request *IdempotencyRequest) { request.RequestHash = "" }},
		{name: "expiry", mutate: func(request *IdempotencyRequest) { request.ExpiresAt = now }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := valid
			test.mutate(&request)
			if err := request.Validate(now); err == nil {
				t.Fatal("Validate() error = nil")
			}
		})
	}
}
