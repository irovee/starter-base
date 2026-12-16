package buildercapability

import (
	"context"
	"errors"
	"time"

	"github.com/irovee/starter-base/scope"
)

// Invocation is the provider-neutral call made by the Data runtime. Scope is
// carried separately from Body so it can only originate from trusted context.
// Tenant-specific scope binding (tenant.ID authority) is provided by the
// enterprise adapter; base validation only enforces structural presence.
type Invocation struct {
	Capability      string
	Version         string
	Resource        string
	Operation       ResourceOperation
	RecordID        string
	ActorID         string
	IdempotencyKey  string
	ExpectedVersion int64
	Cursor          string
	Limit           int
	Body            map[string]any
}

type InvocationResult struct {
	Record     *RecordEnvelope
	Records    []RecordEnvelope
	NextCursor string
}

type RecordEnvelope struct {
	ID        string
	Version   int64
	Values    map[string]any
	CreatedAt time.Time
	UpdatedAt time.Time
}

// Invoker is implemented by a module runtime gateway. Implementations are
// responsible for service identity, authorization and the exact response
// schema declared by ResourceOperation. The scope carries trusted
// ownership; see scope.FromContext for resolution.
type Invoker interface {
	Invoke(context.Context, scope.ID, Invocation) (InvocationResult, error)
}

// ValidateInvocation checks the structural invocation contract. Reserved
// scope keys (for example client-supplied tenant identifiers) are rejected
// through ValidateInvocationBodyKeys so enterprise deployments own the exact
// forbidden-key policy.
func ValidateInvocation(invocation Invocation) error {
	if invocation.Capability == "" || invocation.Version == "" || invocation.Resource == "" || invocation.Operation.Operation == "" {
		return errors.New("capability, version, resource and operation are required")
	}
	return nil
}

// ValidateInvocationBodyKeys rejects reserved ownership keys supplied inside
// the untrusted invocation body. Pass the deployment's reserved keys;
// enterprise tenants forbid "tenant_id" via the EE tenant helper.
func ValidateInvocationBodyKeys(invocation Invocation, reserved ...string) error {
	if err := ValidateInvocation(invocation); err != nil {
		return err
	}
	for _, key := range reserved {
		if key == "" {
			continue
		}
		if _, exists := invocation.Body[key]; exists {
			return errors.New(key + " is forbidden in capability invocation body")
		}
	}
	return nil
}
