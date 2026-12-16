package moduleops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	baseenv "github.com/irovee/starter-base/env"
)

type ConcurrencyPolicy string

const (
	ConcurrencyForbid  ConcurrencyPolicy = "forbid"
	ConcurrencyReplace ConcurrencyPolicy = "replace"
	ConcurrencyAllow   ConcurrencyPolicy = "allow"
)

type RetryPolicy struct {
	MaxAttempts int
	Backoff     time.Duration
	MaxBackoff  time.Duration
}

// RetryAtError lets a handler request one exact durable retry instant. The
// worker still applies the declared attempt limit; handlers cannot use this
// contract to extend an exhausted job indefinitely.
type RetryAtError interface {
	error
	RetryAt() time.Time
}

type ScheduleScope string

const (
	ScheduleScopeGlobal      ScheduleScope = "global"
	ScheduleScopeTenant      ScheduleScope = "tenant"
	ScheduleScopePartitioned ScheduleScope = "partitioned"
)

type MisfirePolicy string

const (
	MisfireSkip    MisfirePolicy = "skip"
	MisfireRunOnce MisfirePolicy = "run_once"
	MisfireCatchUp MisfirePolicy = "catch_up"
)

// ScheduleDefinition declares a recurring trigger. Runtime repositories
// materialize it into scheduled_jobs; module handlers only execute leases.
type ScheduleDefinition struct {
	Cron         string
	Timezone     string
	Scope        ScheduleScope
	Misfire      MisfirePolicy
	Jitter       time.Duration
	Enabled      bool
	ConfigPrefix string
}

type JobDefinition struct {
	Availability JobAvailability
	ReasonCode   string
	Reason       string
	Key          string
	Timeout      time.Duration
	Concurrency  ConcurrencyPolicy
	Retry        RetryPolicy
	Schedule     *ScheduleDefinition
}

// ResolveJobDefinitions applies environment-specific schedule configuration
// while retaining module declarations as safe defaults. The canonical prefix
// is <MODULE>_<JOB KEY WITHOUT A DUPLICATE MODULE PREFIX>, normalized to
// uppercase underscores (for example NOTIFICATION_QUEUE_DELIVERY).
func ResolveJobDefinitions(module string, definitions []JobDefinition) ([]JobDefinition, error) {
	resolved := append([]JobDefinition(nil), definitions...)
	manual := strings.EqualFold(strings.TrimSpace(os.Getenv("AUTOMATION_MODE")), "manual")
	for index := range resolved {
		if resolved[index].Schedule == nil {
			continue
		}
		schedule := *resolved[index].Schedule
		if !schedule.Enabled {
			schedule.Enabled = true
		}
		prefix := strings.TrimSpace(schedule.ConfigPrefix)
		if prefix == "" {
			prefix = scheduleConfigPrefix(module, resolved[index].Key)
		}
		if raw, exists := os.LookupEnv(prefix + "_ENABLED"); exists {
			enabled, err := strconv.ParseBool(strings.TrimSpace(raw))
			if err != nil {
				return nil, fmt.Errorf("%s_ENABLED must be boolean: %w", prefix, err)
			}
			schedule.Enabled = enabled
		}
		if raw, exists := os.LookupEnv(prefix + "_CRON"); exists {
			schedule.Cron = strings.TrimSpace(raw)
		}
		if raw, exists := os.LookupEnv(prefix + "_TIMEZONE"); exists {
			schedule.Timezone = strings.TrimSpace(raw)
		}
		if raw, exists := os.LookupEnv(prefix + "_MISFIRE_POLICY"); exists {
			schedule.Misfire = MisfirePolicy(strings.TrimSpace(raw))
		}
		if raw, exists := os.LookupEnv(prefix + "_JITTER"); exists {
			value, err := time.ParseDuration(strings.TrimSpace(raw))
			if err != nil || value < 0 {
				return nil, fmt.Errorf("%s_JITTER must be a non-negative Go duration", prefix)
			}
			schedule.Jitter = value
		}
		if raw, exists := os.LookupEnv(prefix + "_TIMEOUT"); exists {
			value, err := time.ParseDuration(strings.TrimSpace(raw))
			if err != nil || value <= 0 {
				return nil, fmt.Errorf("%s_TIMEOUT must be a positive Go duration", prefix)
			}
			resolved[index].Timeout = value
		}
		if raw, exists := os.LookupEnv(prefix + "_MAX_ATTEMPTS"); exists {
			value, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil || value < 1 || value > 100 {
				return nil, fmt.Errorf("%s_MAX_ATTEMPTS must be between 1 and 100", prefix)
			}
			resolved[index].Retry.MaxAttempts = value
		}
		for suffix, target := range map[string]*time.Duration{
			"_RETRY_BACKOFF": &resolved[index].Retry.Backoff,
			"_MAX_BACKOFF":   &resolved[index].Retry.MaxBackoff,
		} {
			if raw, exists := os.LookupEnv(prefix + suffix); exists {
				value, err := time.ParseDuration(strings.TrimSpace(raw))
				if err != nil || value < 0 {
					return nil, fmt.Errorf("%s%s must be a non-negative Go duration", prefix, suffix)
				}
				*target = value
			}
		}
		if raw, exists := os.LookupEnv(prefix + "_CONCURRENCY"); exists {
			resolved[index].Concurrency = ConcurrencyPolicy(strings.TrimSpace(raw))
		}
		if manual {
			schedule.Enabled = false
		}
		schedule.ConfigPrefix = prefix
		if err := ValidateScheduleDefinition(schedule); err != nil {
			return nil, fmt.Errorf("job %q environment schedule: %w", resolved[index].Key, err)
		}
		resolved[index].Schedule = &schedule
	}
	return resolved, nil
}

// AutomaticSchedulingEnabled reports whether timer-driven operational work is
// permitted in this process. Manual commands remain available to their owners.
func AutomaticSchedulingEnabled() bool {
	return !strings.EqualFold(strings.TrimSpace(os.Getenv("AUTOMATION_MODE")), "manual")
}

func scheduleConfigPrefix(module, jobKey string) string {
	module = strings.TrimSpace(module)
	jobKey = strings.TrimSpace(jobKey)
	if strings.HasPrefix(jobKey, module+".") {
		jobKey = strings.TrimPrefix(jobKey, module+".")
	}
	normalize := func(value string) string {
		return strings.ToUpper(strings.NewReplacer(".", "_", "-", "_").Replace(value))
	}
	return normalize(module) + "_" + normalize(jobKey)
}

type JobLease struct {
	JobID      string
	RunID      string
	WorkerID   string
	Module     string
	JobKey     string
	TenantID   string
	Payload    []byte
	Attempt    int
	LeaseUntil time.Time
}

type jobExecutionContextKey struct{}

// JobExecutionContext is an opaque, non-authoritative link from work performed
// in a scheduled handler to the lease and attempt which invoked it.
type JobExecutionContext struct {
	JobID, RunID, JobKey, Module string
	TenantID                     string
	Attempt                      int
}

// WithJobExecution binds the current durable scheduler execution to a handler
// context so outbound observability events can link to the Crons/Jobs API.
func WithJobExecution(ctx context.Context, lease JobLease) context.Context {
	return context.WithValue(ctx, jobExecutionContextKey{}, JobExecutionContext{
		JobID: lease.JobID, RunID: lease.RunID, JobKey: lease.JobKey,
		Module: lease.Module, TenantID: lease.TenantID, Attempt: lease.Attempt,
	})
}

// JobExecutionFromContext returns execution metadata for observability only.
// These identifiers never establish tenant or job authority.
func JobExecutionFromContext(ctx context.Context) (JobExecutionContext, bool) {
	value, ok := ctx.Value(jobExecutionContextKey{}).(JobExecutionContext)
	return value, ok && value.RunID != "" && value.JobKey != ""
}

// OneOffJob is a durable, immediately or subsequently available execution
// request tied to one module-owned operation aggregate.
type OneOffJob struct {
	Module, JobKey, TenantID, OperationID, IdempotencyKey, PayloadDigest string
	Payload                                                              []byte
	AvailableAt                                                          time.Time
	MaxAttempts                                                          int
}

type OneOffJobReservation struct {
	JobID     string
	Duplicate bool
}

// OneOffSchedulerStore extends the recurring scheduler with module-owned
// operation enqueueing and point-in-time lease checks. Scheduled business
// commits additionally require JobLeaseFencer in their repository transaction.
type OneOffSchedulerStore interface {
	EnqueueOneOff(context.Context, OneOffJob) (OneOffJobReservation, error)
	CancelOneOff(context.Context, string, string, time.Time) error
	AssertLease(context.Context, JobLease) error
}

// JobLeaseFencer protects scheduled business writes from concurrent reclaim.
// Call inside the same repository transaction as the aggregate mutation, after
// external I/O. Locks are held until transaction completion; no lease is renewed.
// AssertLease alone is a point-in-time check and does not provide this guarantee.
type JobLeaseFencer interface {
	FenceLease(context.Context, JobLease) error
}

// SchedulerStore is the repository boundary for durable scheduled work. Its
// implementation belongs in a repository package; workers never use SQL or an
// ORM directly.
type SchedulerStore interface {
	ClaimAndRenew(ctx context.Context, workerID string, now time.Time, leaseDuration time.Duration, limit int, eligibleJobKeys []string, active []JobLease) (ClaimCycle, error)
	Complete(ctx context.Context, lease JobLease, completedAt time.Time) error
	Fail(ctx context.Context, lease JobLease, failedAt time.Time, retryAt *time.Time, reason string) error
}

// ClaimCycle is the result of the worker's single periodic database statement.
// Renewed contains the job IDs whose lease ownership was retained. Leases are
// newly claimed jobs only.
type ClaimCycle struct {
	Leases  []JobLease
	Renewed map[string]time.Time
}

type JobHandler interface {
	HandleJob(ctx context.Context, lease JobLease) error
}

// JobRegistration binds one durable job declaration to its executable handler.
// Registrations are composed into the service database's single Worker.
type JobRegistration struct {
	Definition JobDefinition
	Handler    JobHandler
}

// ComposeRegistrations validates registrations and returns the inputs expected
// by NewWorker and NewScheduleReconciler.
func ComposeRegistrations(registrations ...JobRegistration) ([]JobDefinition, map[string]JobHandler, error) {
	definitions := make([]JobDefinition, 0, len(registrations))
	handlers := make(map[string]JobHandler, len(registrations))
	for _, registration := range registrations {
		key := strings.TrimSpace(registration.Definition.Key)
		if key == "" || (registration.Handler == nil && registration.Definition.Executable()) {
			return nil, nil, fmt.Errorf("job registration definition key and handler are required")
		}
		if _, exists := handlers[key]; exists {
			return nil, nil, fmt.Errorf("job registration %q is duplicated", key)
		}
		registration.Definition.Key = key
		definitions = append(definitions, registration.Definition)
		handlers[key] = registration.Handler
	}
	if err := ValidateJobDefinitions(definitions); err != nil {
		return nil, nil, err
	}
	return definitions, handlers, nil
}

type WorkerConfig struct {
	Module         string
	Name           string
	WorkerID       string
	PollInterval   time.Duration
	LeaseDuration  time.Duration
	BatchSize      int
	MaxConcurrency int
	ClaimEnabled   bool
}

// Worker is compatible with httpx.BackgroundService without importing httpx.
// Runtime ownership, cancellation, and shutdown remain in Base.
type Worker struct {
	config       WorkerConfig
	store        SchedulerStore
	definitions  map[string]JobDefinition
	handlers     map[string]JobHandler
	now          func() time.Time
	claimEnabled bool
}

func NewWorker(config WorkerConfig, store SchedulerStore, definitions []JobDefinition, handlers map[string]JobHandler) (*Worker, error) {
	var err error
	config, err = ResolveWorkerConfig(config)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(config.Module) == "" || strings.TrimSpace(config.Name) == "" || strings.TrimSpace(config.WorkerID) == "" {
		return nil, fmt.Errorf("scheduler worker module, name, and worker ID are required")
	}
	if config.PollInterval <= 0 || config.BatchSize < 1 {
		return nil, fmt.Errorf("scheduler poll interval and positive batch size are required")
	}
	if config.LeaseDuration <= config.PollInterval {
		return nil, fmt.Errorf("scheduler lease duration must exceed poll interval")
	}
	if store == nil {
		return nil, fmt.Errorf("scheduler store is required")
	}
	definitions, err = ResolveJobDefinitions(config.Module, definitions)
	if err != nil {
		return nil, err
	}
	if err := ValidateJobDefinitions(definitions); err != nil {
		return nil, err
	}
	definitionByKey := make(map[string]JobDefinition, len(definitions))
	for _, definition := range definitions {
		definitionByKey[definition.Key] = definition
		if handlers[definition.Key] == nil && definition.Executable() {
			return nil, fmt.Errorf("scheduler handler %q is required", definition.Key)
		}
	}
	for key, handler := range handlers {
		if handler == nil && definitionByKey[key].Executable() {
			return nil, fmt.Errorf("scheduler handler %q is nil", key)
		}
		if _, exists := definitionByKey[key]; !exists {
			return nil, fmt.Errorf("scheduler handler %q has no job definition", key)
		}
	}
	if catalog, ok := store.(JobCatalogConfig); ok {
		policies := make([]JobPolicy, 0, len(definitions))
		for _, definition := range definitions {
			policies = append(policies, definition.Policy())
		}
		if err := catalog.ConfigureJobCatalog(policies); err != nil {
			return nil, err
		}
	}
	return &Worker{config: config, store: store, definitions: definitionByKey, handlers: handlers, now: time.Now, claimEnabled: config.ClaimEnabled}, nil
}

// ResolveWorkerConfig applies the process-wide background-work environment.
// ClaimEnabled defaults to true so the zero-value remains production-safe for
// existing composition code; the environment is the authoritative kill switch.
func ResolveWorkerConfig(config WorkerConfig) (WorkerConfig, error) {
	config.ClaimEnabled = true
	// Embedded workers may be used independently. Process runtimes always select
	// their lifecycle through LoadRuntimeMode; an explicit mode also governs this worker.
	if strings.TrimSpace(os.Getenv("DEPLOYMENT_RUNTIME_MODE")) != "" {
		mode, err := baseenv.LoadRuntimeMode()
		if err != nil {
			return WorkerConfig{}, err
		}
		config.ClaimEnabled = mode.RunsBackground()
	}
	if raw, ok := os.LookupEnv("BACKGROUND_WORK_CLAIM_ENABLED"); ok {
		enabled, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return WorkerConfig{}, fmt.Errorf("BACKGROUND_WORK_CLAIM_ENABLED must be boolean: %w", err)
		}
		config.ClaimEnabled = enabled
	}
	if raw, ok := os.LookupEnv("BACKGROUND_WORK_POLL_INTERVAL"); ok {
		value, err := time.ParseDuration(strings.TrimSpace(raw))
		if err != nil || value <= 0 {
			return WorkerConfig{}, fmt.Errorf("BACKGROUND_WORK_POLL_INTERVAL must be a positive Go duration")
		}
		config.PollInterval = value
	}
	if raw, ok := os.LookupEnv("BACKGROUND_WORK_BATCH_SIZE"); ok {
		value, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || value < 1 || value > 100 {
			return WorkerConfig{}, fmt.Errorf("BACKGROUND_WORK_BATCH_SIZE must be between 1 and 100")
		}
		config.BatchSize = value
	}
	if raw, ok := os.LookupEnv("BACKGROUND_WORK_MAX_CONCURRENCY"); ok {
		value, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || value < 1 || value > 1000 {
			return WorkerConfig{}, fmt.Errorf("BACKGROUND_WORK_MAX_CONCURRENCY must be between 1 and 1000")
		}
		config.MaxConcurrency = value
	}
	if raw, ok := os.LookupEnv("BACKGROUND_WORK_LEASE_DURATION"); ok {
		value, err := time.ParseDuration(strings.TrimSpace(raw))
		if err != nil || value <= 0 {
			return WorkerConfig{}, fmt.Errorf("BACKGROUND_WORK_LEASE_DURATION must be a positive Go duration")
		}
		config.LeaseDuration = value
	}
	if config.MaxConcurrency == 0 {
		config.MaxConcurrency = config.BatchSize
	}
	if config.LeaseDuration == 0 {
		config.LeaseDuration = 3 * config.PollInterval
	}
	return config, nil
}

func (worker *Worker) Name() string { return worker.config.Name }

func (worker *Worker) Run(ctx context.Context) error {
	if !worker.claimEnabled {
		<-ctx.Done()
		return nil
	}
	ticker := time.NewTicker(worker.config.PollInterval)
	defer ticker.Stop()
	type executionResult struct {
		lease JobLease
		err   error
	}
	results := make(chan executionResult, worker.config.MaxConcurrency)
	active := map[string]struct {
		lease  JobLease
		cancel context.CancelFunc
	}{}
	runCycle := func() error {
		activeLeases := make([]JobLease, 0, len(active))
		for _, item := range active {
			activeLeases = append(activeLeases, item.lease)
		}
		capacity := worker.config.MaxConcurrency - len(active)
		if capacity > worker.config.BatchSize {
			capacity = worker.config.BatchSize
		}
		keys := make([]string, 0, len(worker.definitions))
		for key, definition := range worker.definitions {
			if definition.Executable() {
				keys = append(keys, key)
			}
		}
		cycle, err := worker.store.ClaimAndRenew(ctx, worker.config.WorkerID, worker.now().UTC(), worker.config.LeaseDuration, capacity, keys, activeLeases)
		if err != nil {
			return fmt.Errorf("claim and renew scheduled jobs: %w", err)
		}
		for id, item := range active {
			until, renewed := cycle.Renewed[id]
			if !renewed {
				item.cancel()
				delete(active, id)
				continue
			}
			item.lease.LeaseUntil = until
			active[id] = item
		}
		for _, lease := range cycle.Leases {
			definition, defined := worker.definitions[lease.JobKey]
			handler := worker.handlers[lease.JobKey]
			if !defined || handler == nil {
				if err := worker.store.Fail(ctx, lease, worker.now().UTC(), nil, "job handler is not registered"); err != nil {
					return err
				}
				continue
			}
			jobContext, cancel := context.WithTimeout(ctx, definition.Timeout)
			active[lease.JobID] = struct {
				lease  JobLease
				cancel context.CancelFunc
			}{lease: lease, cancel: cancel}
			jobContext = WithJobExecution(jobContext, lease)
			go func(jobContext context.Context, lease JobLease, handler JobHandler) {
				results <- executionResult{lease: lease, err: handler.HandleJob(jobContext, lease)}
			}(jobContext, lease, handler)
		}
		return nil
	}
	if err := runCycle(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			for _, item := range active {
				item.cancel()
			}
			return nil
		case result := <-results:
			item, exists := active[result.lease.JobID]
			if !exists {
				continue
			}
			item.cancel()
			delete(active, result.lease.JobID)
			if result.err != nil {
				failedAt := worker.now().UTC()
				definition := worker.definitions[result.lease.JobKey]
				if err := worker.store.Fail(ctx, result.lease, failedAt, retryTimeForError(definition.Retry, result.lease.Attempt, failedAt, result.err), result.err.Error()); err != nil {
					return err
				}
			} else if err := worker.store.Complete(ctx, result.lease, worker.now().UTC()); err != nil {
				return err
			}
		case <-ticker.C:
			if err := runCycle(); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
	}
}

func (worker *Worker) RunOnce(ctx context.Context) error {
	if !worker.claimEnabled {
		return nil
	}
	now := worker.now().UTC()
	keys := make([]string, 0, len(worker.definitions))
	for key, definition := range worker.definitions {
		if definition.Executable() {
			keys = append(keys, key)
		}
	}
	cycle, err := worker.store.ClaimAndRenew(ctx, worker.config.WorkerID, now, worker.config.LeaseDuration, worker.config.BatchSize, keys, nil)
	if err != nil {
		return fmt.Errorf("claim scheduled jobs: %w", err)
	}
	for _, lease := range cycle.Leases {
		definition, defined := worker.definitions[lease.JobKey]
		handler, exists := worker.handlers[lease.JobKey]
		if !defined || !exists {
			if err := worker.store.Fail(ctx, lease, worker.now().UTC(), nil, "job handler is not registered"); err != nil {
				return fmt.Errorf("fail unregistered job %s: %w", lease.JobKey, err)
			}
			continue
		}
		if !lease.LeaseUntil.IsZero() && !lease.LeaseUntil.After(now) {
			if err := worker.store.Fail(ctx, lease, worker.now().UTC(), nil, "job lease expired before execution"); err != nil {
				return fmt.Errorf("fail expired job %s: %w", lease.JobKey, err)
			}
			continue
		}
		jobContext, cancel := context.WithTimeout(ctx, definition.Timeout)
		jobContext = WithJobExecution(jobContext, lease)
		handleErr := handler.HandleJob(jobContext, lease)
		cancel()
		if handleErr != nil {
			failedAt := worker.now().UTC()
			retryAt := retryTimeForError(definition.Retry, lease.Attempt, failedAt, handleErr)
			if storeErr := worker.store.Fail(ctx, lease, failedAt, retryAt, handleErr.Error()); storeErr != nil {
				return fmt.Errorf("record failed job %s: %w", lease.JobKey, storeErr)
			}
			continue
		}
		if err := worker.store.Complete(ctx, lease, worker.now().UTC()); err != nil {
			return fmt.Errorf("complete job %s: %w", lease.JobKey, err)
		}
	}
	return nil
}

func retryTime(policy RetryPolicy, attempt int, failedAt time.Time) *time.Time {
	if attempt < 1 {
		attempt = 1
	}
	if attempt >= policy.MaxAttempts {
		return nil
	}
	backoff := policy.Backoff
	for current := 1; current < attempt; current++ {
		if backoff >= policy.MaxBackoff/2 {
			backoff = policy.MaxBackoff
			break
		}
		backoff *= 2
	}
	if backoff > policy.MaxBackoff {
		backoff = policy.MaxBackoff
	}
	retryAt := failedAt.Add(backoff)
	return &retryAt
}

func retryTimeForError(policy RetryPolicy, attempt int, failedAt time.Time, err error) *time.Time {
	if attempt >= policy.MaxAttempts {
		return nil
	}
	var requested RetryAtError
	if errors.As(err, &requested) {
		at := requested.RetryAt().UTC()
		if at.After(failedAt.UTC()) {
			return &at
		}
	}
	return retryTime(policy, attempt, failedAt)
}

func ValidateJobDefinitions(definitions []JobDefinition) error {
	seen := map[string]struct{}{}
	for _, definition := range definitions {
		if err := definition.Policy().Validate(); err != nil {
			return err
		}
		if !stableNamePattern.MatchString(strings.TrimSpace(definition.Key)) {
			return fmt.Errorf("job key %q is not a stable key", definition.Key)
		}
		if _, exists := seen[definition.Key]; exists {
			return fmt.Errorf("duplicate job key %q", definition.Key)
		}
		seen[definition.Key] = struct{}{}
		if definition.Timeout <= 0 {
			return fmt.Errorf("job %q timeout must be positive", definition.Key)
		}
		switch definition.Concurrency {
		case ConcurrencyForbid, ConcurrencyReplace, ConcurrencyAllow:
		default:
			return fmt.Errorf("job %q has invalid concurrency policy %q", definition.Key, definition.Concurrency)
		}
		if definition.Retry.MaxAttempts < 1 || definition.Retry.Backoff < 0 || definition.Retry.MaxBackoff < definition.Retry.Backoff {
			return fmt.Errorf("job %q has invalid retry policy", definition.Key)
		}
		if definition.Schedule != nil {
			if err := ValidateScheduleDefinition(*definition.Schedule); err != nil {
				return fmt.Errorf("job %q schedule: %w", definition.Key, err)
			}
		}
	}
	return nil
}

func ValidateScheduleDefinition(definition ScheduleDefinition) error {
	if strings.TrimSpace(definition.Cron) == "" {
		return fmt.Errorf("cron expression is required")
	}
	if _, err := parseCronExpression(definition.Cron); err != nil {
		return err
	}
	if strings.TrimSpace(definition.Timezone) == "" {
		return fmt.Errorf("timezone is required")
	}
	if _, err := time.LoadLocation(definition.Timezone); err != nil {
		return fmt.Errorf("invalid timezone %q: %w", definition.Timezone, err)
	}
	switch definition.Scope {
	case ScheduleScopeGlobal, ScheduleScopeTenant, ScheduleScopePartitioned:
	default:
		return fmt.Errorf("invalid schedule scope %q", definition.Scope)
	}
	switch definition.Misfire {
	case MisfireSkip, MisfireRunOnce, MisfireCatchUp:
	default:
		return fmt.Errorf("invalid misfire policy %q", definition.Misfire)
	}
	if definition.Jitter < 0 {
		return fmt.Errorf("jitter cannot be negative")
	}
	return nil
}
