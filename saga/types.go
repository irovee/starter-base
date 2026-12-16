// Package saga provides durable, code-defined orchestration mechanics without
// owning product workflow decisions.
package saga

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/entityflow"
)

type RunStatus string

const (
	RunQueued             RunStatus = "queued"
	RunRunning            RunStatus = "running"
	RunWaiting            RunStatus = "waiting_event"
	RunWaitingExternal    RunStatus = "waiting_external"
	RunCompensating       RunStatus = "compensating"
	RunCompleted          RunStatus = "completed"
	RunCompensated        RunStatus = "compensated"
	RunFailed             RunStatus = "failed"
	RunCancelled          RunStatus = "cancelled"
	RunManualIntervention RunStatus = "manual_intervention"
)

type StepStatus string

const (
	StepPending         StepStatus = "pending"
	StepLeased          StepStatus = "leased"
	StepWaiting         StepStatus = "waiting_event"
	StepWaitingExternal StepStatus = "waiting_external"
	StepCompleted       StepStatus = "completed"
	StepRetry           StepStatus = "retry"
	StepCompensating    StepStatus = "compensating"
	StepCompensated     StepStatus = "compensated"
	StepFailed          StepStatus = "failed"
)

type WorkKind string

const (
	WorkExecute    WorkKind = "execute"
	WorkCompensate WorkKind = "compensate"
)

type StepDefinition struct {
	Key          string
	Handler      string
	Compensates  bool
	MaxAttempts  int
	Timeout      time.Duration
	RetryBackoff []time.Duration
}

type Definition struct {
	Name         string
	Version      int
	EntityScoped bool
	Steps        []StepDefinition
}

func (d Definition) Validate() error {
	if strings.TrimSpace(d.Name) == "" || d.Version <= 0 || len(d.Steps) == 0 {
		return errors.New("saga definition name, positive version, and steps are required")
	}
	seen := map[string]struct{}{}
	for i, step := range d.Steps {
		if strings.TrimSpace(step.Key) == "" || strings.TrimSpace(step.Handler) == "" {
			return fmt.Errorf("saga step %d requires key and handler", i)
		}
		if _, ok := seen[step.Key]; ok {
			return fmt.Errorf("duplicate saga step key %q", step.Key)
		}
		seen[step.Key] = struct{}{}
		if step.MaxAttempts < 0 {
			return fmt.Errorf("saga step %q max attempts cannot be negative", step.Key)
		}
		for _, delay := range step.RetryBackoff {
			if delay <= 0 {
				return fmt.Errorf("saga step %q retry backoff must be positive", step.Key)
			}
		}
	}
	return nil
}

type StartCommand struct {
	DefinitionName    string
	DefinitionVersion int
	BusinessKey       string
	IdempotencyKey    string
	ActorID           string
	EntityLinks       []entityflow.EntityLink
	Input             json.RawMessage
}

type Run struct {
	ID                string
	TenantID          string
	DefinitionName    string
	DefinitionVersion int
	BusinessKey       string
	EntityLinks       []entityflow.EntityLink
	IdempotencyKey    string
	ActorID           string
	Status            RunStatus
	Input             json.RawMessage
	Output            json.RawMessage
	ErrorCode         string
	ErrorMessage      string
	Revision          int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type StepContext struct {
	RunID          string
	RunRevision    int64
	TenantID       string
	BusinessKey    string
	EntityLinks    []entityflow.EntityLink
	StepKey        string
	Attempt        int
	IdempotencyKey string
	Input          json.RawMessage
	PriorResults   map[string]json.RawMessage
	Signal         json.RawMessage
}

type Outcome struct {
	// Non-nil records explicitly declare record coverage, including an empty set.
	Records []RecordReference
	// EntityLinks declares newly created or explicitly associated records. The
	// links are appended to saga history atomically with successful completion.
	EntityLinks    []entityflow.EntityLink
	Output         json.RawMessage
	WaitEvent      string
	CorrelationKey string
	ExternalWait   *ExternalWait
}

type ExternalWait struct {
	CorrelationKey string
	EventType      string
	EventVersion   int
	ExpectedDigest string
	Deadline       time.Time
	Checkpoint     json.RawMessage
}

func (w ExternalWait) Validate(now time.Time) error {
	if strings.TrimSpace(w.CorrelationKey) == "" || strings.TrimSpace(w.EventType) == "" || w.EventVersion < 1 || strings.TrimSpace(w.ExpectedDigest) == "" || w.Deadline.IsZero() {
		return errors.New("external wait requires correlation, event type/version, digest, and deadline")
	}
	if !w.Deadline.After(now) {
		return errors.New("external wait deadline must be in the future")
	}
	if len(w.Checkpoint) == 0 || !json.Valid(w.Checkpoint) {
		return errors.New("external wait checkpoint must be valid JSON")
	}
	return nil
}

type ExternalOutcome string

const (
	ExternalSucceeded ExternalOutcome = "succeeded"
	ExternalRejected  ExternalOutcome = "rejected"
	ExternalFailed    ExternalOutcome = "failed"
)

type ExternalFact struct {
	EventID, RunID, StepKey, CorrelationKey, EventType, Digest string
	EventVersion                                               int
	Outcome                                                    ExternalOutcome
	Payload                                                    json.RawMessage
	OccurredAt                                                 time.Time
}

func (f ExternalFact) Validate() error {
	if strings.TrimSpace(f.EventID) == "" || strings.TrimSpace(f.RunID) == "" || strings.TrimSpace(f.StepKey) == "" || strings.TrimSpace(f.CorrelationKey) == "" || strings.TrimSpace(f.EventType) == "" || strings.TrimSpace(f.Digest) == "" || f.EventVersion < 1 || f.OccurredAt.IsZero() || len(f.Payload) == 0 || !json.Valid(f.Payload) {
		return errors.New("external fact requires exact identity, contract, digest, time, and JSON payload")
	}
	switch f.Outcome {
	case ExternalSucceeded, ExternalRejected, ExternalFailed:
	default:
		return fmt.Errorf("unsupported external outcome %q", f.Outcome)
	}
	return nil
}

type Handler interface {
	Execute(context.Context, StepContext) (Outcome, error)
	Compensate(context.Context, StepContext) error
}

type HandlerFuncs struct {
	ExecuteFunc    func(context.Context, StepContext) (Outcome, error)
	CompensateFunc func(context.Context, StepContext) error
}

func (h HandlerFuncs) Execute(ctx context.Context, step StepContext) (Outcome, error) {
	if h.ExecuteFunc == nil {
		return Outcome{}, errors.New("saga execute handler is required")
	}
	return h.ExecuteFunc(ctx, step)
}

func (h HandlerFuncs) Compensate(ctx context.Context, step StepContext) error {
	if h.CompensateFunc == nil {
		return nil
	}
	return h.CompensateFunc(ctx, step)
}

type PermanentError struct{ Err error }

func (e PermanentError) Error() string {
	if e.Err == nil {
		return "permanent saga failure"
	}
	return e.Err.Error()
}
func (e PermanentError) Unwrap() error { return e.Err }

type Work struct {
	Run Run
	// EntityLinks contains the run's accumulated exact links plus links returned
	// by the currently executing step until its completion is persisted.
	EntityLinks  []entityflow.EntityLink
	Step         StepDefinition
	Kind         WorkKind
	Attempt      int
	LeaseOwner   string
	PriorResults map[string]json.RawMessage
	Signal       json.RawMessage
}

// RecoveryStep is a data-minimized operator projection of persisted Saga work.
// It deliberately excludes Saga input, output, signals, and external checkpoints.
type RecoveryStep struct {
	Key          string     `json:"key"`
	Status       StepStatus `json:"status"`
	Kind         WorkKind   `json:"kind"`
	Attempt      int        `json:"attempt"`
	MaxAttempts  int        `json:"max_attempts"`
	AvailableAt  time.Time  `json:"available_at"`
	LeaseUntil   *time.Time `json:"lease_until,omitempty"`
	ErrorCode    string     `json:"error_code,omitempty"`
	WaitEvent    string     `json:"wait_event,omitempty"`
	WaitVersion  int        `json:"wait_version,omitempty"`
	WaitDeadline *time.Time `json:"wait_deadline,omitempty"`
}

// RecoveryInspection exposes only state required to diagnose and safely resume
// internal work. External wait payloads and customer data are never projected.
type RecoveryRun struct {
	ID                string                  `json:"run_id"`
	TenantID          string                  `json:"-"`
	DefinitionName    string                  `json:"definition_name"`
	DefinitionVersion int                     `json:"definition_version"`
	BusinessKey       string                  `json:"business_key"`
	EntityLinks       []entityflow.EntityLink `json:"entity_links,omitempty"`
	Status            RunStatus               `json:"status"`
	Revision          int64                   `json:"revision"`
	ErrorCode         string                  `json:"error_code,omitempty"`
	CreatedAt         time.Time               `json:"created_at"`
	UpdatedAt         time.Time               `json:"updated_at"`
}

type RecoveryInspection struct {
	Run   RecoveryRun    `json:"run"`
	Steps []RecoveryStep `json:"steps"`
}

// ResumeCommand is a revision-checked, digest-bound operator command. SourceEvidence
// is an opaque reference to immutable supporting evidence, never a synthetic fact.
type ResumeCommand struct {
	RunID            string `json:"run_id"`
	StepKey          string `json:"step_key"`
	IdempotencyKey   string `json:"idempotency_key"`
	ExpectedRevision int64  `json:"expected_revision"`
	ActorID          string `json:"actor_id"`
	Reason           string `json:"reason"`
	SourceEvidence   string `json:"source_evidence"`
}

func (c ResumeCommand) Validate() error {
	for name, value := range map[string]string{"run ID": c.RunID, "step key": c.StepKey, "idempotency key": c.IdempotencyKey, "actor ID": c.ActorID, "reason": c.Reason, "source evidence": c.SourceEvidence} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("saga recovery %s is required", name)
		}
	}
	if c.ExpectedRevision < 1 {
		return errors.New("saga recovery expected revision must be positive")
	}
	if len(c.IdempotencyKey) > 160 || len(c.StepKey) > 160 || len(c.ActorID) > 120 || len(c.Reason) > 1000 || len(c.SourceEvidence) > 512 {
		return errors.New("saga recovery command exceeds field limits")
	}
	return nil
}

type ClaimOptions struct {
	WorkerID string
	LeaseTTL time.Duration
	Now      time.Time
}

type Store interface {
	Start(context.Context, Run, Definition) (Run, bool, error)
	Get(context.Context, string, string) (Run, error)
	Claim(context.Context, ClaimOptions, *Registry) (Work, error)
	Complete(context.Context, Work, json.RawMessage, time.Time) error
	Wait(context.Context, Work, string, string, time.Time) error
	WaitExternal(context.Context, Work, ExternalWait, time.Time) error
	Retry(context.Context, Work, string, string, time.Time, time.Time) error
	Fail(context.Context, Work, string, string, time.Time) error
	CompleteCompensation(context.Context, Work, time.Time) error
	FailCompensation(context.Context, Work, string, string, time.Time) error
	Signal(context.Context, string, string, string, json.RawMessage, time.Time) (Run, bool, error)
	ResumeExternal(context.Context, string, ExternalFact, time.Time) (Run, bool, error)
	Cancel(context.Context, string, string, string, time.Time) (Run, error)
}

// RecoveryStore is an optional governed extension. Keeping it separate avoids
// forcing ordinary Saga stores to expose operator mutation capabilities.
type RecoveryStore interface {
	InspectRecovery(context.Context, string, string) (RecoveryInspection, error)
	ResumeRetry(context.Context, string, ResumeCommand, time.Time) (RecoveryInspection, bool, error)
}

var ErrNoWork = errors.New("saga: no claimable work")
