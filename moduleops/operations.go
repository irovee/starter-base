package moduleops

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/scope"
)

var ErrOperationConflict = errors.New("operation state or revision changed")
var ErrOperationNotFound = errors.New("operation not found")

// OperationQuery carries only server-derived tenant authority. Cursor is an
// opaque UUID ordering boundary, never an offset across mutable queue rows.
type OperationQuery struct {
	TenantID       string
	Infrastructure bool
	Cursor         string
	Limit          int
	Status         string
	JobKey         string
	JobID          string
}

type JobSummary struct {
	Availability       JobAvailability `json:"availability"`
	AvailabilityReason string          `json:"availability_reason"`
	ExecutionHeld      bool            `json:"execution_held"`
	HoldReason         string          `json:"hold_reason"`
	ID                 string          `json:"id"`
	JobKey             string          `json:"job_key"`
	Kind               string          `json:"kind" gorm:"column:job_kind"`
	Scope              string          `json:"scope" gorm:"column:scope_type"`
	Status             string          `json:"status"`
	Schedule           string          `json:"schedule"`
	Timezone           string          `json:"timezone"`
	NextRunAt          time.Time       `json:"next_run_at"`
	Attempts           int             `json:"attempts"`
	MaxAttempts        int             `json:"max_attempts"`
	Paused             bool            `json:"paused" gorm:"column:operator_paused"`
	Revision           int64           `json:"revision" gorm:"column:operator_revision"`
	WorkerID           string          `json:"worker_id" gorm:"column:locked_by"`
	LeaseUntil         *time.Time      `json:"lease_until,omitempty"`
	Actions            []string        `json:"actions" gorm:"-"`
}

type JobAttempt struct {
	ID          string     `json:"id"`
	JobID       string     `json:"job_id"`
	Attempt     int        `json:"attempt"`
	WorkerID    string     `json:"worker_id"`
	Status      string     `json:"status"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	HeartbeatAt *time.Time `json:"heartbeat_at,omitempty"`
	ErrorCode   string     `json:"error_code,omitempty"`
}

type WorkerOwner struct {
	WorkerID    string    `json:"worker_id"`
	Generation  int64     `json:"generation"`
	HeartbeatAt time.Time `json:"heartbeat_at"`
	LeaseUntil  time.Time `json:"lease_until"`
	Active      bool      `json:"active" gorm:"-"`
}

// JobRunHealth is one bounded, data-minimized background run record for
// health introspection: when it ran and how it ended. No payloads,
// arguments, or tenant identifiers.
type JobRunHealth struct {
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Outcome    string     `json:"outcome"`
	ErrorCode  string     `json:"error_code,omitempty"`
}

// JobHealth is one background job's operator state for health
// introspection: what it is, when it runs next, and its most recent runs
// (newest first). No tenant identifiers.
type JobHealth struct {
	JobKey   string         `json:"job_key"`
	Kind     string         `json:"kind"`
	Schedule string         `json:"schedule"`
	Status   string         `json:"status"`
	NextRun  *time.Time     `json:"next_run_at,omitempty"`
	LastRuns []JobRunHealth `json:"last_runs"`
}

// JobHealthStore is the narrow introspection port behind health job
// summaries. It reads only job metadata and run outcomes across tenants;
// implementations must not return payloads, arguments, or tenant IDs.
type JobHealthStore interface {
	ListJobHealth(ctx context.Context, runsPerJob int) ([]JobHealth, error)
}

const MaxFlowHealthRecords = 40

// FlowHealthRecord is a bounded, non-identifying aggregate produced by the
// owning module for its readiness projection. FlowKey, Stage, and State are
// stable labels; the record intentionally has no tenant, run, entity, actor,
// payload, or raw-error fields.
type FlowHealthRecord struct {
	FlowKey    string
	Stage      string
	State      string
	Count      int64
	SampleSize int64
	OldestAt   *time.Time
	LatestAt   *time.Time
}

// FlowHealthReporter is implemented by an owning module repository. Its
// queries must be bounded and remain inside that module's own database.
type FlowHealthReporter interface {
	ListFlowHealth(context.Context, int) ([]FlowHealthRecord, error)
}

type OperationCommand struct {
	ID               string `json:"command_id" binding:"required"`
	Action           string `json:"action" binding:"required,oneof=pause resume trigger retry cancel"`
	ExpectedRevision int64  `json:"expected_revision" binding:"required,min=1"`
	Reason           string `json:"reason" binding:"required,max=1024"`
	JobID            string `json:"-"`
	ActorID          string `json:"-"`
	TenantID         string `json:"-"`
	Infrastructure   bool   `json:"-"`
}

type OperationReceipt struct {
	CommandID string `json:"command_id"`
	JobID     string `json:"job_id"`
	Revision  int64  `json:"revision"`
	Duplicate bool   `json:"duplicate"`
}

type OperationsStore interface {
	ListOperations(context.Context, OperationQuery) ([]JobSummary, error)
	ListOperationAttempts(context.Context, OperationQuery) ([]JobAttempt, error)
	InspectWorkerOwner(context.Context) ([]WorkerOwner, error)
	ExecuteOperation(context.Context, OperationCommand) (OperationReceipt, error)
}

// OperationsService is the shared use-case boundary. HTTP does not invoke a
// handler or mutate queue rows directly.
type OperationsService struct{ store OperationsStore }

func NewOperationsService(store OperationsStore) (*OperationsService, error) {
	if store == nil {
		return nil, fmt.Errorf("operations store is required")
	}
	return &OperationsService{store: store}, nil
}
func operationQuery(ctx context.Context, q OperationQuery) (OperationQuery, error) {
	if strings.TrimSpace(q.TenantID) == "" {
		id, ok := scope.FromContext(ctx)
		if !ok || id == nil || id.String() == "" {
			return q, fmt.Errorf("authenticated tenant is required")
		}
		q.TenantID = id.String()
	} else if _, err := scope.Parse(q.TenantID); err != nil {
		return q, fmt.Errorf("authenticated tenant is required: %w", err)
	}
	if q.Limit == 0 {
		q.Limit = 50
	}
	if q.Limit < 1 || q.Limit > 100 {
		return q, fmt.Errorf("limit must be between 1 and 100")
	}
	return q, nil
}
func (s *OperationsService) Jobs(ctx context.Context, q OperationQuery) ([]JobSummary, error) {
	q, err := operationQuery(ctx, q)
	if err != nil {
		return nil, err
	}
	rows, err := s.store.ListOperations(ctx, q)
	for i := range rows {
		rows[i].Actions = JobActions(rows[i])
	}
	return rows, err
}
func (s *OperationsService) Attempts(ctx context.Context, q OperationQuery) ([]JobAttempt, error) {
	q, err := operationQuery(ctx, q)
	if err != nil {
		return nil, err
	}
	return s.store.ListOperationAttempts(ctx, q)
}
func (s *OperationsService) Workers(ctx context.Context) ([]WorkerOwner, error) {
	return s.store.InspectWorkerOwner(ctx)
}
func (s *OperationsService) Execute(ctx context.Context, c OperationCommand) (OperationReceipt, error) {
	q, err := operationQuery(ctx, OperationQuery{})
	if err != nil {
		return OperationReceipt{}, err
	}
	c.TenantID = q.TenantID
	if c.ID == "" || c.JobID == "" || strings.TrimSpace(c.ActorID) == "" || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 1024 || c.ExpectedRevision < 1 {
		return OperationReceipt{}, fmt.Errorf("command identity, actor, reason and revision are required")
	}
	return s.store.ExecuteOperation(ctx, c)
}
func JobActions(job JobSummary) []string {
	actions := []string{}
	if job.Availability != "" && job.Availability != JobRegistered {
		if job.Kind == "recurring" && !job.Paused {
			actions = append(actions, "pause")
		}
		if job.Kind == "one_off" && (job.Status == "pending" || job.Status == "retry") {
			actions = append(actions, "cancel")
		}
		return actions
	}
	if job.ExecutionHeld {
		if job.Status == "failed" {
			return []string{"retry"}
		}
		if job.Status == "pending" || job.Status == "retry" || job.Status == "disabled" {
			actions = append(actions, "resume")
			if job.Kind == "one_off" {
				actions = append(actions, "cancel")
			}
		}
		return actions
	}
	if job.Kind == "recurring" {
		if job.Paused {
			return []string{"resume"}
		}
		actions = append(actions, "pause")
		if job.Status == "pending" || job.Status == "retry" {
			actions = append(actions, "trigger")
		}
	} else if !strings.HasPrefix(job.JobKey, "base.") {
		if job.Status == "failed" {
			actions = append(actions, "retry")
		}
		if job.Status == "pending" || job.Status == "retry" {
			actions = append(actions, "cancel")
		}
	}
	return actions
}

func (s *OperationsService) JobPolicies(ctx context.Context) ([]JobPolicy, error) {
	if reader, ok := s.store.(JobCatalogReader); ok {
		return reader.ListJobPolicies(ctx)
	}
	return nil, nil
}
