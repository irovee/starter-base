package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
)

const recoveryTestTenant = "01890f8e-7b6d-7cc0-88c4-dc0c0c07398f"

type recoveryStoreStub struct {
	deadLetters []moduleops.DeadLetterRecord
	terminal    []moduleops.TerminalOutboxFailureRecord
	replayed    moduleops.GovernedDeadLetterReplay
}

func (s *recoveryStoreStub) InspectDeadLetters(_ context.Context, q moduleops.DeadLetterQuery) ([]moduleops.DeadLetterRecord, error) {
	if q.TenantID != recoveryTestTenant || q.ModuleName != "billing" {
		return nil, moduleops.ErrRecoveryNotFound
	}
	return s.deadLetters, nil
}
func (s *recoveryStoreStub) InspectTerminalOutboxFailures(context.Context, moduleops.TerminalOutboxFailureQuery) ([]moduleops.TerminalOutboxFailureRecord, error) {
	return s.terminal, nil
}
func (s *recoveryStoreStub) ReplayDeadLetterGoverned(_ context.Context, cmd moduleops.GovernedDeadLetterReplay, handler events.Handler, audit moduleops.RecoveryAuditWriter) (moduleops.DeadLetterReplayReceipt, error) {
	s.replayed = cmd
	if err := handler.Handle(context.Background(), s.deadLetters[0].Envelope); err != nil {
		return moduleops.DeadLetterReplayReceipt{}, err
	}
	if err := audit.RecordRecoveryAudit(context.Background(), moduleops.RecoveryAuditEvidence{ActionID: cmd.CommandID}); err != nil {
		return moduleops.DeadLetterReplayReceipt{}, err
	}
	return moduleops.DeadLetterReplayReceipt{CommandID: cmd.CommandID, DeadLetterID: cmd.ID, CorrelationID: cmd.CorrelationID, AcceptedAt: cmd.OccurredAt}, nil
}

func TestRecoveryCertificationHandlerUsesClaimsAndExactStoredReplay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	now := time.Date(2026, 8, 11, 10, 0, 0, 0, time.UTC)
	envelope := events.Envelope{EventID: "event-1", EventType: "sales.order.accepted", Version: 1, OccurredAt: now, TenantID: recoveryTestTenant, SourceModule: "sales"}
	store := &recoveryStoreStub{deadLetters: []moduleops.DeadLetterRecord{{ID: "dead-1", ModuleName: "billing", TenantID: recoveryTestTenant, ConsumerGroup: "billing-orders", QueueFamily: "billing-orders-v1", Envelope: envelope}}}
	var replayed events.Envelope
	var audited string
	handler, err := NewRecoveryCertificationHandler(RecoveryCertificationConfig{
		Controller: RecoveryControllerConfig{Module: "billing", Audience: "billing-api", Store: store,
			ReplayHandler: events.HandlerFunc(func(_ context.Context, event events.Envelope) error { replayed = event; return nil }),
			AuditWriter: moduleops.RecoveryAuditWriterFunc(func(_ context.Context, evidence moduleops.RecoveryAuditEvidence) error {
				audited = evidence.ActionID
				return nil
			}), Now: func() time.Time { return now }},
		Authenticate: recoveryTestAuth("billing-api", []string{"billing.recovery.execute"}),
		Router:       recoveryTestRouterConfig(),
	})
	if err != nil {
		t.Fatal(err)
	}
	body := `{"reason":"consumer correction verified","source_evidence_id":"audit-previous","correlation_id":"corr-1","command_id":"cmd-1","expected_envelope_digest":"` + strings.Repeat("a", 64) + `","expected_payload_digest":"` + strings.Repeat("b", 64) + `","expected_consumer_group":"billing-orders","expected_queue_family":"billing-orders-v1"}`
	request := httptest.NewRequest(http.MethodPost, RecoveryPath+"/dead-letters/dead-1/replay", bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || replayed.EventID != "event-1" || audited != "cmd-1" {
		t.Fatalf("status=%d replayed=%#v audited=%q body=%s", response.Code, replayed, audited, response.Body.String())
	}
	if store.replayed.TenantID != recoveryTestTenant || store.replayed.ActorID != "service-operator" || store.replayed.ActorType != "service" {
		t.Fatalf("untrusted replay subject: %#v", store.replayed)
	}
}

func TestRecoveryRoutesRejectWrongAudienceAndUnknownFields(t *testing.T) {
	store := &recoveryStoreStub{deadLetters: []moduleops.DeadLetterRecord{{Envelope: events.Envelope{EventID: "event-1"}}}}
	controller := RecoveryControllerConfig{Module: "billing", Audience: "billing-api", Store: store, ReplayHandler: events.HandlerFunc(func(context.Context, events.Envelope) error { return nil }), AuditWriter: moduleops.RecoveryAuditWriterFunc(func(context.Context, moduleops.RecoveryAuditEvidence) error { return nil })}
	for name, testCase := range map[string]struct {
		audience, body string
		want           int
	}{
		"wrong audience": {"payment-api", `{}`, http.StatusForbidden},
		"unknown field":  {"billing-api", `{"tenant_id":"` + recoveryTestTenant + `"}`, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			handler, err := NewRecoveryCertificationHandler(RecoveryCertificationConfig{Controller: controller, Authenticate: recoveryTestAuth(testCase.audience, []string{"billing.recovery.execute"}), Router: recoveryTestRouterConfig()})
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, RecoveryPath+"/dead-letters/dead-1/replay", bytes.NewBufferString(testCase.body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			if response.Code != testCase.want {
				t.Fatalf("status=%d want=%d body=%s", response.Code, testCase.want, response.Body.String())
			}
		})
	}
}

func TestRecoveryListDoesNotExposeEnvelope(t *testing.T) {
	store := &recoveryStoreStub{deadLetters: []moduleops.DeadLetterRecord{{ID: "dead-1", ModuleName: "billing", TenantID: recoveryTestTenant, ConsumerGroup: "billing-orders", QueueFamily: "billing-orders-v1", Envelope: events.Envelope{EventID: "secret-event"}}}}
	handler, err := NewRecoveryCertificationHandler(RecoveryCertificationConfig{Controller: RecoveryControllerConfig{Module: "billing", Audience: "billing-api", Store: store, ReplayHandler: events.HandlerFunc(func(context.Context, events.Envelope) error { return nil }), AuditWriter: moduleops.RecoveryAuditWriterFunc(func(context.Context, moduleops.RecoveryAuditEvidence) error { return nil })}, Authenticate: recoveryTestAuth("billing-api", []string{"billing.recovery.read"}), Router: recoveryTestRouterConfig()})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, RecoveryPath+"/dead-letters", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK || bytes.Contains(response.Body.Bytes(), []byte("secret-event")) {
		t.Fatalf("response=%d %s", response.Code, response.Body.String())
	}
	var decoded DeadLetterListResponse
	if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil || len(decoded.Items) != 1 {
		t.Fatalf("decode=%#v err=%v", decoded, err)
	}
}

func TestRecoveryCertificationFactoryRequiresAuthentication(t *testing.T) {
	_, err := NewRecoveryCertificationHandler(RecoveryCertificationConfig{})
	if err == nil {
		t.Fatal("expected missing authentication rejection")
	}
}

func TestProductionRecoveryFactoryRequiresMiddleware(t *testing.T) {
	_, err := NewRecoveryHandler(RecoveryHandlerConfig{})
	if err == nil {
		t.Fatal("expected missing production middleware rejection")
	}
}

func recoveryTestAuth(audience string, permissions []string) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims := &httpx.Claims{RegisteredClaims: jwt.RegisteredClaims{Subject: "service-operator", Audience: jwt.ClaimStrings{audience}}, TenantID: recoveryTestTenant, ClientID: "commerce-operations", Permissions: permissions}
		ctx := httpx.WithClaims(c.Request.Context(), claims)
		if parsed, err := httpx.ParseTenantID(recoveryTestTenant); err == nil {
			ctx = httpx.WithTenantID(ctx, parsed)
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func recoveryTestRouterConfig() httpx.RouterConfig {
	return httpx.RouterConfig{EnableSecurity: true, AccessLogs: true, Readiness: map[string]httpx.HealthCheck{"store": func(context.Context) error { return nil }}}
}
