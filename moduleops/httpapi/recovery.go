package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	baseerrors "github.com/irovee/starter-base/errors"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/swaggerparams"
)

const RecoveryPath = "/module-operations/recovery"

type RecoveryControllerConfig struct {
	Module, Audience string
	Store            moduleops.GovernedRecoveryStore
	ReplayHandler    events.Handler
	AuditWriter      moduleops.RecoveryAuditWriter
	Now              func() time.Time
}

type RecoveryController struct {
	module, audience string
	store            moduleops.GovernedRecoveryStore
	replay           events.Handler
	audit            moduleops.RecoveryAuditWriter
	now              func() time.Time
}

type DeadLetterSummary struct {
	ID                    string    `json:"id"`
	ConsumerGroup         string    `json:"consumer_group"`
	QueueFamily           string    `json:"queue_family"`
	EnvelopeDigest        string    `json:"envelope_digest"`
	PayloadDigest         string    `json:"payload_digest"`
	Attempts              int       `json:"attempts"`
	ErrorDigest           string    `json:"error_digest"`
	ReconciliationEventID string    `json:"reconciliation_event_id"`
	FailedAt              time.Time `json:"failed_at"`
	CreatedAt             time.Time `json:"created_at"`
}

type DeadLetterInspection struct {
	DeadLetterSummary
	Envelope events.Envelope `json:"envelope"`
}

type TerminalOutboxSummary struct {
	ID                    string    `json:"id"`
	OutboxID              string    `json:"outbox_id"`
	EventID               string    `json:"event_id"`
	EventType             string    `json:"event_type"`
	AggregateID           string    `json:"aggregate_id"`
	EventVersion          int       `json:"event_version"`
	Attempt               int       `json:"attempt"`
	ErrorDigest           string    `json:"error_digest"`
	ReconciliationEventID string    `json:"reconciliation_event_id"`
	FailedAt              time.Time `json:"failed_at"`
	CreatedAt             time.Time `json:"created_at"`
}

type TerminalOutboxInspection struct {
	TerminalOutboxSummary
	Envelope events.Envelope `json:"envelope"`
}

type DeadLetterListResponse struct {
	Items []DeadLetterSummary `json:"items"`
}

type TerminalOutboxListResponse struct {
	Items []TerminalOutboxSummary `json:"items"`
}

type ReplayDeadLetterRequest struct {
	Reason                 string `json:"reason" binding:"required,max=1024"`
	SourceEvidenceID       string `json:"source_evidence_id" binding:"required,max=512"`
	CorrelationID          string `json:"correlation_id" binding:"required,max=256"`
	CommandID              string `json:"command_id" binding:"required,max=256"`
	ExpectedEnvelopeDigest string `json:"expected_envelope_digest" binding:"required,len=64"`
	ExpectedPayloadDigest  string `json:"expected_payload_digest" binding:"required,len=64"`
	ExpectedConsumerGroup  string `json:"expected_consumer_group" binding:"required,max=256"`
	ExpectedQueueFamily    string `json:"expected_queue_family" binding:"required,max=256"`
}

type ReplayDeadLetterResponse struct {
	CommandID     string    `json:"command_id"`
	DeadLetterID  string    `json:"dead_letter_id"`
	CorrelationID string    `json:"correlation_id"`
	AcceptedAt    time.Time `json:"accepted_at"`
}

func NewRecoveryController(config RecoveryControllerConfig) (*RecoveryController, error) {
	config.Module, config.Audience = strings.TrimSpace(config.Module), strings.TrimSpace(config.Audience)
	if config.Module == "" || config.Audience == "" {
		return nil, fmt.Errorf("recovery module and exact audience are required")
	}
	if config.Store == nil || config.ReplayHandler == nil || config.AuditWriter == nil {
		return nil, fmt.Errorf("recovery store, transactional replay handler, and Audit writer are required")
	}
	if config.Now == nil {
		config.Now = time.Now
	}
	return &RecoveryController{module: config.Module, audience: config.Audience, store: config.Store, replay: config.ReplayHandler, audit: config.AuditWriter, now: config.Now}, nil
}

func RegisterRecoveryRoutes(router gin.IRoutes, controller *RecoveryController) error {
	if controller == nil {
		return fmt.Errorf("recovery controller is required")
	}
	return httpx.RegisterRoutes(router, controller, RecoveryRoutes(controller.module))
}

func RecoveryRoutes(module string) []httpx.RouteDef[*RecoveryController] {
	read := httpx.ResourceAction(module, "recovery", httpx.ActionRead, "inspect durable recovery evidence").Code
	execute := httpx.ResourceAction(module, "recovery", httpx.PermissionAction("execute"), "replay exact durable dead-letter evidence").Code
	wrap := func(permission httpx.Permission, handler func(*RecoveryController) gin.HandlerFunc) func(*RecoveryController) gin.HandlerFunc {
		return func(controller *RecoveryController) gin.HandlerFunc {
			return httpx.RequirePermissionClaimsHandler(httpx.PermissionClaimsPolicy{RequiredPermission: string(permission), ExactPermission: true}, func(_ *gin.Context, claims *httpx.Claims) error {
				for _, grant := range claims.Permissions {
					if strings.Contains(grant, "*") {
						return baseerrors.NewWithCode(baseerrors.KindForbidden, "auth.permission_denied", "wildcard grants are forbidden on recovery routes", nil)
					}
				}
				return nil
			}, controller.requireService(handler(controller)))
		}
	}
	return []httpx.RouteDef[*RecoveryController]{
		{Name: "RecoveryDeadLettersList", Method: http.MethodGet, Path: RecoveryPath + "/dead-letters", Handler: wrap(read, func(c *RecoveryController) gin.HandlerFunc { return c.listDeadLetters }), Doc: recoveryDoc(module, "List dead-letter evidence", "httpapi.DeadLetterListResponse"), Security: httpx.RouteSecurity{Permission: httpx.Permission(read)}},
		{Name: "RecoveryDeadLettersInspect", Method: http.MethodGet, Path: RecoveryPath + "/dead-letters/:id", Handler: wrap(read, func(c *RecoveryController) gin.HandlerFunc { return c.inspectDeadLetter }), Doc: recoveryDoc(module, "Inspect exact dead-letter envelope", "httpapi.DeadLetterInspection"), Security: httpx.RouteSecurity{Permission: httpx.Permission(read)}},
		{Name: "RecoveryDeadLettersReplay", Method: http.MethodPost, Path: RecoveryPath + "/dead-letters/:id/replay", Handler: wrap(execute, func(c *RecoveryController) gin.HandlerFunc { return c.replayDeadLetter }), Doc: recoveryDoc(module, "Replay exact dead-letter envelope", "httpapi.ReplayDeadLetterResponse"), Security: httpx.RouteSecurity{Permission: httpx.Permission(execute)}},
		{Name: "RecoveryTerminalOutboxList", Method: http.MethodGet, Path: RecoveryPath + "/terminal-outbox", Handler: wrap(read, func(c *RecoveryController) gin.HandlerFunc { return c.listTerminalOutbox }), Doc: recoveryDoc(module, "List terminal outbox failures", "httpapi.TerminalOutboxListResponse"), Security: httpx.RouteSecurity{Permission: httpx.Permission(read)}},
		{Name: "RecoveryTerminalOutboxInspect", Method: http.MethodGet, Path: RecoveryPath + "/terminal-outbox/:id", Handler: wrap(read, func(c *RecoveryController) gin.HandlerFunc { return c.inspectTerminalOutbox }), Doc: recoveryDoc(module, "Inspect terminal outbox failure", "httpapi.TerminalOutboxInspection"), Security: httpx.RouteSecurity{Permission: httpx.Permission(read)}},
	}
}

func recoveryDoc(module, summary, response string) swaggerparams.RouteDoc {
	return swaggerparams.RouteDoc{Tag: module + "-recovery", Summary: summary, ResponseType: response, ResponseImport: "github.com/irovee/starter-base/moduleops/httpapi"}
}

func (controller *RecoveryController) requireService(next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		claims, ok := httpx.RequireSubjectClaims(c, httpx.SubjectClaimsPolicy{})
		if !ok {
			return
		}
		if strings.TrimSpace(claims.ClientID) == "" || len(claims.Audience) != 1 || strings.TrimSpace(claims.Audience[0]) != controller.audience {
			httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindForbidden, "recovery.service_identity_denied", "exact service identity and audience are required", nil), nil)
			return
		}
		next(c)
	}
}

func recoverySubject(c *gin.Context) (*httpx.Claims, string, bool) {
	claims, tenantID, ok := httpx.RequireSubjectTenantClaims(c, httpx.AuthTenantPolicy{RequireContextTenant: true})
	if !ok {
		return nil, "", false
	}
	return claims, tenantID.String(), true
}

func (controller *RecoveryController) listDeadLetters(c *gin.Context) {
	_, tenantID, ok := recoverySubject(c)
	if !ok || !allowedRecoveryQuery(c, "consumer_group", "queue_family", "limit") {
		return
	}
	rows, err := controller.store.InspectDeadLetters(c.Request.Context(), moduleops.DeadLetterQuery{ModuleName: controller.module, TenantID: tenantID, ConsumerGroup: strings.TrimSpace(c.Query("consumer_group")), QueueFamily: strings.TrimSpace(c.Query("queue_family")), Limit: recoveryLimit(c)})
	if err != nil {
		writeRecoveryError(c, err)
		return
	}
	items := make([]DeadLetterSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, deadLetterSummary(row))
	}
	httpx.WriteOK(c, DeadLetterListResponse{Items: items})
}

func (controller *RecoveryController) inspectDeadLetter(c *gin.Context) {
	_, tenantID, ok := recoverySubject(c)
	if !ok || !allowedRecoveryQuery(c) {
		return
	}
	rows, err := controller.store.InspectDeadLetters(c.Request.Context(), moduleops.DeadLetterQuery{ID: strings.TrimSpace(c.Param("id")), ModuleName: controller.module, TenantID: tenantID, Limit: 1})
	if err != nil {
		writeRecoveryError(c, err)
		return
	}
	if len(rows) != 1 {
		writeRecoveryError(c, moduleops.ErrRecoveryNotFound)
		return
	}
	httpx.WriteOK(c, DeadLetterInspection{DeadLetterSummary: deadLetterSummary(rows[0]), Envelope: rows[0].Envelope})
}

func (controller *RecoveryController) replayDeadLetter(c *gin.Context) {
	claims, tenantID, ok := recoverySubject(c)
	if !ok || !allowedRecoveryQuery(c) {
		return
	}
	var request ReplayDeadLetterRequest
	if err := httpx.BindJSONWithOptions(c, &request, httpx.BindOptions{MaxBodyBytes: 16 << 10}); err != nil {
		httpx.WriteError(c, err, nil)
		return
	}
	now := controller.now().UTC()
	command := moduleops.GovernedDeadLetterReplay{DeadLetterReplay: moduleops.DeadLetterReplay{
		ID: strings.TrimSpace(c.Param("id")), ModuleName: controller.module, TenantID: tenantID,
		ActorID: strings.TrimSpace(claims.Subject), Reason: strings.TrimSpace(request.Reason), CorrelationID: strings.TrimSpace(request.CorrelationID),
		ExpectedEnvelopeDigest: strings.TrimSpace(request.ExpectedEnvelopeDigest), CommandID: strings.TrimSpace(request.CommandID),
	}, ActorType: "service", SourceEvidenceID: strings.TrimSpace(request.SourceEvidenceID), ExpectedPayloadDigest: strings.TrimSpace(request.ExpectedPayloadDigest), ExpectedConsumerGroup: strings.TrimSpace(request.ExpectedConsumerGroup), ExpectedQueueFamily: strings.TrimSpace(request.ExpectedQueueFamily), OccurredAt: now}
	receipt, err := controller.store.ReplayDeadLetterGoverned(c.Request.Context(), command, controller.replay, controller.audit)
	if err != nil {
		writeRecoveryError(c, err)
		return
	}
	httpx.WriteOK(c, ReplayDeadLetterResponse{CommandID: receipt.CommandID, DeadLetterID: receipt.DeadLetterID, CorrelationID: receipt.CorrelationID, AcceptedAt: receipt.AcceptedAt})
}

func (controller *RecoveryController) listTerminalOutbox(c *gin.Context) {
	_, tenantID, ok := recoverySubject(c)
	if !ok || !allowedRecoveryQuery(c, "limit") {
		return
	}
	rows, err := controller.store.InspectTerminalOutboxFailures(c.Request.Context(), moduleops.TerminalOutboxFailureQuery{ModuleName: controller.module, TenantID: tenantID, Limit: recoveryLimit(c)})
	if err != nil {
		writeRecoveryError(c, err)
		return
	}
	items := make([]TerminalOutboxSummary, 0, len(rows))
	for _, row := range rows {
		items = append(items, terminalOutboxSummary(row))
	}
	httpx.WriteOK(c, TerminalOutboxListResponse{Items: items})
}

func (controller *RecoveryController) inspectTerminalOutbox(c *gin.Context) {
	_, tenantID, ok := recoverySubject(c)
	if !ok || !allowedRecoveryQuery(c) {
		return
	}
	rows, err := controller.store.InspectTerminalOutboxFailures(c.Request.Context(), moduleops.TerminalOutboxFailureQuery{ID: strings.TrimSpace(c.Param("id")), ModuleName: controller.module, TenantID: tenantID, Limit: 1})
	if err != nil {
		writeRecoveryError(c, err)
		return
	}
	if len(rows) != 1 {
		writeRecoveryError(c, moduleops.ErrRecoveryNotFound)
		return
	}
	httpx.WriteOK(c, TerminalOutboxInspection{TerminalOutboxSummary: terminalOutboxSummary(rows[0]), Envelope: rows[0].Envelope})
}

func deadLetterSummary(row moduleops.DeadLetterRecord) DeadLetterSummary {
	return DeadLetterSummary{ID: row.ID, ConsumerGroup: row.ConsumerGroup, QueueFamily: row.QueueFamily, EnvelopeDigest: row.EnvelopeDigest, PayloadDigest: row.PayloadDigest, Attempts: row.Attempts, ErrorDigest: row.ErrorDigest, ReconciliationEventID: row.ReconciliationEventID, FailedAt: row.FailedAt, CreatedAt: row.CreatedAt}
}

func terminalOutboxSummary(row moduleops.TerminalOutboxFailureRecord) TerminalOutboxSummary {
	return TerminalOutboxSummary{ID: row.ID, OutboxID: row.OutboxID, EventID: row.EventID, EventType: row.EventType, EventVersion: row.EventVersion, AggregateID: row.AggregateID, Attempt: row.Attempt, ErrorDigest: row.ErrorDigest, ReconciliationEventID: row.ReconciliationEventID, FailedAt: row.FailedAt, CreatedAt: row.CreatedAt}
}

func recoveryLimit(c *gin.Context) int {
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		if limit, err := strconv.Atoi(raw); err == nil && limit >= 1 && limit <= 100 {
			return limit
		}
	}
	return 100
}

func allowedRecoveryQuery(c *gin.Context, allowed ...string) bool {
	set := map[string]struct{}{}
	for _, key := range allowed {
		set[key] = struct{}{}
	}
	for key := range c.Request.URL.Query() {
		if _, ok := set[key]; !ok {
			httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindValidation, "recovery.query_invalid", "unsupported recovery query parameter", nil), nil)
			return false
		}
	}
	return true
}

func writeRecoveryError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, moduleops.ErrRecoveryNotFound):
		httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindNotFound, "recovery.not_found", "recovery evidence was not found", err), nil)
	case errors.Is(err, moduleops.ErrRecoveryConflict):
		httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindConflict, "recovery.conflict", "recovery evidence changed or is not replayable", err), nil)
	default:
		httpx.WriteError(c, baseerrors.NewWithCode(baseerrors.KindInternal, "recovery.failed", "recovery operation failed", err), nil)
	}
}

// RecoveryCertificationConfig constructs the same public routes used by
// runtimes while requiring an explicit authentication middleware. It exists so
// certification packs cannot bypass trusted claims or substitute synthetic
// persistence.
type RecoveryCertificationConfig struct {
	Controller   RecoveryControllerConfig
	Authenticate gin.HandlerFunc
	Router       httpx.RouterConfig
}

// RecoveryHandlerConfig composes the governed recovery routes for a production
// owner runtime. Middleware must establish trusted JWT claims and tenant context.
type RecoveryHandlerConfig struct {
	Controller RecoveryControllerConfig
	Middleware []gin.HandlerFunc
	Router     httpx.RouterConfig
}

func NewRecoveryHandler(config RecoveryHandlerConfig) (http.Handler, error) {
	if len(config.Middleware) == 0 {
		return nil, fmt.Errorf("recovery authentication and tenant middleware are required")
	}
	for _, middleware := range config.Middleware {
		if middleware == nil {
			return nil, fmt.Errorf("recovery middleware is required")
		}
	}
	controller, err := NewRecoveryController(config.Controller)
	if err != nil {
		return nil, err
	}
	router, err := httpx.NewProductionGinRouter(config.Router)
	if err != nil {
		return nil, err
	}
	router.Use(config.Middleware...)
	if err := RegisterRecoveryRoutes(router, controller); err != nil {
		return nil, err
	}
	return router, nil
}

func NewRecoveryCertificationHandler(config RecoveryCertificationConfig) (http.Handler, error) {
	if config.Authenticate == nil {
		return nil, fmt.Errorf("certification authentication middleware is required")
	}
	return NewRecoveryHandler(RecoveryHandlerConfig{Controller: config.Controller, Middleware: []gin.HandlerFunc{config.Authenticate}, Router: config.Router})
}
