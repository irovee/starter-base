package modulelifecycle

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/events"
)

const (
	PurgeRequestedEventType = "auth.module_data.purge_requested"
	PurgeCompletedEventType = "auth.module_data.purge_completed"
	PurgeFailedEventType    = "auth.module_data.purge_failed"
	PurgeEventVersion       = 2
)

type PurgeRequest struct {
	JobID      string
	AttemptID  string
	Generation int
	TenantID   string
	AppID      string
	ModuleKey  string
	DueAt      time.Time
}

func (r PurgeRequest) ExecutionID() string {
	if strings.TrimSpace(r.AttemptID) != "" {
		return strings.TrimSpace(r.AttemptID)
	}
	return strings.TrimSpace(r.JobID)
}

func (r PurgeRequest) ExecutionGeneration() int {
	if r.Generation > 0 {
		return r.Generation
	}
	return 1
}

type PurgeTerminalEvidence struct {
	Envelope                                             events.Envelope
	JobID, AttemptID, TenantID, AppID, ModuleKey         string
	Generation                                           int
	ManifestVersion, ManifestHash, ResultDigest, Outcome string
	DeletedRows, AnonymizedRows, RetainedRows            int64
	RetentionEvidenceRefs                                []string
	FailedStep, ErrorCode                                string
	Attempts                                             int
}

type PurgeFailure struct {
	ManifestVersion string
	ManifestHash    string
	FailedStep      string
	ErrorCode       string
	Attempts        int
	ResultDigest    string
}

type PurgeResult struct {
	ManifestVersion       string
	ManifestHash          string
	DeletedRows           int64
	AnonymizedRows        int64
	RetainedRows          int64
	RetentionEvidenceRefs []string
	ResultDigest          string
}

func NewPurgeRequested(request PurgeRequest, occurredAt time.Time) (events.Envelope, error) {
	if err := request.Validate(); err != nil {
		return events.Envelope{}, err
	}
	event := events.Envelope{
		EventID: request.ExecutionID(), EventType: PurgeRequestedEventType, Version: PurgeEventVersion,
		OccurredAt: occurredAt.UTC(), TenantID: request.TenantID, SourceModule: "auth",
		Data: map[string]any{
			"job_id": request.JobID, "attempt_id": request.ExecutionID(), "generation": request.ExecutionGeneration(), "app_id": request.AppID, "module_key": request.ModuleKey,
			"due_at": request.DueAt.UTC().Format(time.RFC3339Nano),
		},
	}
	return event, event.Validate()
}

func ParsePurgeRequested(event events.Envelope) (PurgeRequest, error) {
	if event.EventType != PurgeRequestedEventType {
		return PurgeRequest{}, fmt.Errorf("unexpected module lifecycle event %q", event.EventType)
	}
	if event.Version != PurgeEventVersion {
		return PurgeRequest{}, fmt.Errorf("unsupported purge event version %d", event.Version)
	}
	dueAt, err := time.Parse(time.RFC3339Nano, stringField(event.Data, "due_at"))
	if err != nil {
		return PurgeRequest{}, fmt.Errorf("invalid due_at: %w", err)
	}
	request := PurgeRequest{
		JobID: stringField(event.Data, "job_id"), AttemptID: stringField(event.Data, "attempt_id"), Generation: intField(event.Data, "generation"), TenantID: strings.TrimSpace(event.TenantID),
		AppID: stringField(event.Data, "app_id"), ModuleKey: stringField(event.Data, "module_key"), DueAt: dueAt,
	}
	if err := request.Validate(); err != nil {
		return PurgeRequest{}, err
	}
	if request.ExecutionID() != strings.TrimSpace(event.EventID) {
		return PurgeRequest{}, fmt.Errorf("attempt_id must match event_id")
	}
	if request.AttemptID == request.JobID && request.Generation == 1 {
		request.AttemptID = ""
		request.Generation = 0
	}
	return request, nil
}

// NewPurgeCompleted preserves the current SIT contract until every module
// switches atomically to the proof-bearing lifecycle contract.
func NewPurgeCompleted(request PurgeRequest, occurredAt time.Time) (events.Envelope, error) {
	return NewPurgeCompletedWithResult(request, PurgeResult{
		ManifestVersion: "legacy-v1",
		ManifestHash:    "legacy-v1",
		ResultDigest:    "legacy-v1",
	}, occurredAt)
}

func NewPurgeCompletedWithResult(request PurgeRequest, result PurgeResult, occurredAt time.Time) (events.Envelope, error) {
	if err := request.Validate(); err != nil {
		return events.Envelope{}, err
	}
	if strings.TrimSpace(result.ManifestVersion) == "" || strings.TrimSpace(result.ManifestHash) == "" || strings.TrimSpace(result.ResultDigest) == "" {
		return events.Envelope{}, fmt.Errorf("purge completion manifest version, hash, and result digest are required")
	}
	outcome := "completed"
	if result.RetainedRows > 0 {
		outcome = "completed_with_retention"
	}
	retentionEvidenceRefs := result.RetentionEvidenceRefs
	if retentionEvidenceRefs == nil {
		retentionEvidenceRefs = []string{}
	}
	event := events.Envelope{
		EventID: request.ExecutionID() + ":completed", EventType: PurgeCompletedEventType, Version: PurgeEventVersion,
		OccurredAt: occurredAt.UTC(), TenantID: request.TenantID, SourceModule: request.ModuleKey,
		Data: map[string]any{
			"job_id": request.JobID, "attempt_id": request.ExecutionID(), "generation": request.ExecutionGeneration(), "app_id": request.AppID, "module_key": request.ModuleKey,
			"manifest_version": result.ManifestVersion, "manifest_hash": result.ManifestHash,
			"deleted_rows": result.DeletedRows, "anonymized_rows": result.AnonymizedRows,
			"retained_rows": result.RetainedRows, "retention_evidence_refs": retentionEvidenceRefs,
			"result_digest": result.ResultDigest, "outcome": outcome,
		},
	}
	return event, event.Validate()
}

func NewPurgeFailed(request PurgeRequest, failure PurgeFailure, occurredAt time.Time) (events.Envelope, error) {
	if err := request.Validate(); err != nil {
		return events.Envelope{}, err
	}
	if strings.TrimSpace(failure.ManifestVersion) == "" || strings.TrimSpace(failure.ManifestHash) == "" ||
		strings.TrimSpace(failure.FailedStep) == "" || strings.TrimSpace(failure.ErrorCode) == "" ||
		failure.Attempts < 1 || strings.TrimSpace(failure.ResultDigest) == "" {
		return events.Envelope{}, fmt.Errorf("purge failure proof is incomplete")
	}
	event := events.Envelope{
		EventID: request.ExecutionID() + ":failed", EventType: PurgeFailedEventType, Version: PurgeEventVersion,
		OccurredAt: occurredAt.UTC(), TenantID: request.TenantID, SourceModule: request.ModuleKey,
		Data: map[string]any{
			"job_id": request.JobID, "attempt_id": request.ExecutionID(), "generation": request.ExecutionGeneration(), "app_id": request.AppID, "module_key": request.ModuleKey,
			"manifest_version": failure.ManifestVersion, "manifest_hash": failure.ManifestHash,
			"failed_step": failure.FailedStep, "error_code": failure.ErrorCode,
			"attempts": failure.Attempts, "result_digest": failure.ResultDigest,
		},
	}
	return event, event.Validate()
}

func (r PurgeRequest) Validate() error {
	for name, value := range map[string]string{"job_id": r.JobID, "tenant_id": r.TenantID, "app_id": r.AppID, "module_key": r.ModuleKey} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%s is required", name)
		}
	}
	if r.DueAt.IsZero() {
		return fmt.Errorf("due_at is required")
	}
	if r.ExecutionID() == "" || r.ExecutionGeneration() < 1 {
		return fmt.Errorf("attempt_id and positive generation are required")
	}
	return nil
}

func ParsePurgeTerminal(event events.Envelope) (PurgeTerminalEvidence, error) {
	if event.Version != PurgeEventVersion || (event.EventType != PurgeCompletedEventType && event.EventType != PurgeFailedEventType) {
		return PurgeTerminalEvidence{}, fmt.Errorf("unsupported purge terminal event")
	}
	e := PurgeTerminalEvidence{Envelope: event, JobID: stringField(event.Data, "job_id"), AttemptID: stringField(event.Data, "attempt_id"), Generation: intField(event.Data, "generation"), TenantID: strings.TrimSpace(event.TenantID), AppID: stringField(event.Data, "app_id"), ModuleKey: stringField(event.Data, "module_key"), ManifestVersion: stringField(event.Data, "manifest_version"), ManifestHash: stringField(event.Data, "manifest_hash"), ResultDigest: stringField(event.Data, "result_digest")}
	if e.JobID == "" || e.AttemptID == "" || e.Generation < 1 || e.TenantID == "" || e.AppID == "" || e.ModuleKey == "" || e.ManifestVersion == "" || e.ManifestHash == "" || e.ResultDigest == "" {
		return PurgeTerminalEvidence{}, fmt.Errorf("purge terminal identity and proof are required")
	}
	if event.SourceModule != e.ModuleKey {
		return PurgeTerminalEvidence{}, fmt.Errorf("purge terminal source does not match module")
	}
	suffix := ":completed"
	if event.EventType == PurgeFailedEventType {
		suffix = ":failed"
	}
	if event.EventID != e.AttemptID+suffix {
		return PurgeTerminalEvidence{}, fmt.Errorf("purge terminal event id does not match attempt")
	}
	if event.EventType == PurgeCompletedEventType {
		e.Outcome = stringField(event.Data, "outcome")
		e.DeletedRows = int64Field(event.Data, "deleted_rows")
		e.AnonymizedRows = int64Field(event.Data, "anonymized_rows")
		e.RetainedRows = int64Field(event.Data, "retained_rows")
		refs, ok := event.Data["retention_evidence_refs"].([]any)
		if ok {
			for _, ref := range refs {
				value, ok := ref.(string)
				if !ok || strings.TrimSpace(value) == "" {
					return PurgeTerminalEvidence{}, fmt.Errorf("invalid retention evidence reference")
				}
				e.RetentionEvidenceRefs = append(e.RetentionEvidenceRefs, strings.TrimSpace(value))
			}
		} else if typed, ok := event.Data["retention_evidence_refs"].([]string); ok {
			e.RetentionEvidenceRefs = typed
		}
		if e.Outcome != "completed" && e.Outcome != "completed_with_retention" {
			return PurgeTerminalEvidence{}, fmt.Errorf("invalid purge completion outcome")
		}
		if e.DeletedRows < 0 || e.AnonymizedRows < 0 || e.RetainedRows < 0 {
			return PurgeTerminalEvidence{}, fmt.Errorf("purge row counts cannot be negative")
		}
	} else {
		e.Outcome = "failed"
		e.FailedStep = stringField(event.Data, "failed_step")
		e.ErrorCode = stringField(event.Data, "error_code")
		e.Attempts = intField(event.Data, "attempts")
		if e.FailedStep == "" || e.ErrorCode == "" || e.Attempts < 1 {
			return PurgeTerminalEvidence{}, fmt.Errorf("purge failure proof is incomplete")
		}
	}
	return e, nil
}

func stringField(data map[string]any, key string) string {
	value, ok := data[key].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

func intField(data map[string]any, key string) int { return int(int64Field(data, key)) }
func int64Field(data map[string]any, key string) int64 {
	switch value := data[key].(type) {
	case int:
		return int64(value)
	case int64:
		return value
	case float64:
		if value == float64(int64(value)) {
			return int64(value)
		}
	}
	return -1
}

type DurablePurgeStore interface {
	AcceptPurge(context.Context, events.Envelope, PurgeRequest, PurgeManifest, time.Time) (bool, error)
}

type Handler struct {
	ModuleKey   string
	Manifest    PurgeManifest
	Eligibility *PurgeEligibilityRegistry
	Store       DurablePurgeStore
	Now         func() time.Time
}

func (h Handler) Handle(ctx context.Context, event events.Envelope) error {
	if event.EventType != PurgeRequestedEventType {
		return nil
	}
	request, err := ParsePurgeRequested(event)
	if err != nil {
		return err
	}
	if request.ModuleKey != strings.TrimSpace(h.ModuleKey) {
		return nil
	}
	if h.Store == nil {
		return fmt.Errorf("module purge durable store is required")
	}
	if h.Manifest.Module != strings.TrimSpace(h.ModuleKey) {
		return fmt.Errorf("purge manifest module %q does not match handler module %q", h.Manifest.Module, h.ModuleKey)
	}
	if err := h.Manifest.ValidateWithEligibility(h.Eligibility); err != nil {
		return err
	}
	now := h.Now
	if now == nil {
		now = time.Now
	}
	_, err = h.Store.AcceptPurge(ctx, event, request, h.Manifest, now().UTC())
	return err
}
