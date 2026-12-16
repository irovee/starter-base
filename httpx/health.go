package httpx

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/irovee/starter-base/response"
)

// HealthCheck validates one readiness dependency.
//
// Extension:
//   - Product modules can adapt database, broker, cache, or external service
//     probes into this function shape.
//   - Checks should be bounded by request context deadlines supplied by the
//     HTTP server.
type HealthCheck func(context.Context) error

// Pinger is implemented by database clients that can verify connectivity.
//
// Stability:
//   - This tiny interface lets readiness checks compose sql.DB-like clients
//     without coupling base to a concrete database package.
type Pinger interface {
	PingContext(context.Context) error
}

// processStartTime is captured once per process; every runtime in the
// process (including multi-module packs) reports the same process uptime.
var processStartTime = time.Now()

// ProcessIdentity reports the serving process ID and its uptime in seconds.
// Shared by liveness, readiness, and pack aggregate responses so every
// surface identifies the same process the same way.
func ProcessIdentity() (pid int, uptimeSeconds int64) {
	return os.Getpid(), int64(time.Since(processStartTime).Seconds())
}

// JobRunSummary is one bounded, data-minimized background run record: when
// it ran and how it ended. No payloads, arguments, or tenant identifiers.
type JobRunSummary struct {
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	Outcome    string     `json:"outcome"`
	ErrorCode  string     `json:"error_code,omitempty"`
}

// JobHealthSummary is one background job's operator state: what it is, when
// it runs next, and its most recent runs (newest first, bounded by the
// reporter, at most five).
type JobHealthSummary struct {
	Module   string          `json:"module"`
	JobKey   string          `json:"job_key"`
	Kind     string          `json:"kind,omitempty"`
	Schedule string          `json:"schedule,omitempty"`
	Status   string          `json:"status"`
	NextRun  *time.Time      `json:"next_run_at,omitempty"`
	LastRuns []JobRunSummary `json:"last_runs"`
}

// JobsReporter reports background-job health for the owning module. It is
// implemented over the module's own operations store; Base never reaches
// into product databases. Failures must surface as errors (rendered as a
// jobs_error note) and must never fail readiness.
type JobsReporter interface {
	JobHealth(ctx context.Context) ([]JobHealthSummary, error)
}

// WorkerHealthSummary is one background consumer-loop owner record:
// which worker holds the lease and when it last renewed it. No payloads,
// no tenant identifiers.
type WorkerHealthSummary struct {
	Module      string    `json:"module"`
	WorkerID    string    `json:"worker_id"`
	Generation  int64     `json:"generation"`
	HeartbeatAt time.Time `json:"heartbeat_at"`
	LeaseUntil  time.Time `json:"lease_until"`
	Active      bool      `json:"active"`
}

// FlowHealthSummary is a data-minimized aggregate supplied by one owning
// module. It contains no tenant/run/business identifiers or payloads.
type FlowHealthSummary struct {
	Module     string     `json:"module"`
	FlowKey    string     `json:"flow_key"`
	Stage      string     `json:"stage"`
	State      string     `json:"state"`
	Count      int64      `json:"count"`
	SampleSize int64      `json:"sample_size"`
	OldestAt   *time.Time `json:"oldest_at,omitempty"`
	LatestAt   *time.Time `json:"latest_at,omitempty"`
}

// HealthStatus is the stable health/readiness response body.
//
// API contract:
//   - status is "ok" for successful liveness/readiness responses.
//   - readiness may return "degraded" with per-check status when dependencies
//     fail.
//   - pid and uptime_seconds identify and age the serving process.
//   - jobs carries bounded per-module background-job health when a reporter
//     is attached; jobs_error carries the reporter failure without changing
//     the readiness outcome.
//   - workers carries consumer-loop lease ownership (worker id, last renewal,
//     active) from the same store.
//   - flow_health carries bounded owner-reported aggregate stages; its
//     reporter error never changes readiness.
type HealthStatus struct {
	Status          string                `json:"status"`
	Checks          map[string]string     `json:"checks,omitempty"`
	PID             int                   `json:"pid"`
	UptimeSeconds   int64                 `json:"uptime_seconds"`
	Jobs            []JobHealthSummary    `json:"jobs,omitempty"`
	JobsError       string                `json:"jobs_error,omitempty"`
	Workers         []WorkerHealthSummary `json:"workers,omitempty"`
	FlowHealth      []FlowHealthSummary   `json:"flow_health,omitempty"`
	FlowHealthError string                `json:"flow_health_error,omitempty"`
}

// ValidateReadinessChecks validates a readiness check map without executing
// the checks. Services can call it in tests or release gates when they want the
// readiness route contract enforced without adding work to startup.
func ValidateReadinessChecks(checks map[string]HealthCheck) error {
	if checks == nil {
		return nil
	}
	if len(checks) == 0 {
		return fmt.Errorf("readiness requires at least one check")
	}
	for name := range checks {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("readiness check name is required")
		}
	}
	return nil
}

// HealthHandler returns a liveness handler.
//
// Architecture:
//   - Liveness must not perform dependency checks. It answers whether the
//     process can serve HTTP, while readiness owns dependency state.
func HealthHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		pid, uptime := ProcessIdentity()
		_ = response.WriteJSON(w, http.StatusOK, HealthStatus{Status: "ok", PID: pid, UptimeSeconds: uptime})
	}
}

// ReadinessHandler returns a readiness handler backed by dependency checks.
//
// Side effects:
//   - Executes configured checks for each request.
//   - Does not cache results; callers should keep checks cheap and bounded.
func ReadinessHandler(checks map[string]HealthCheck) http.HandlerFunc {
	return ReadinessHandlerWithJobs(checks, nil)
}

// ReadinessHandlerWithJobs extends ReadinessHandler with bounded background
// job health. The reporter runs under a short timeout; its failure is
// reported as jobs_error and never changes the readiness outcome.
func ReadinessHandlerWithJobs(checks map[string]HealthCheck, reporter JobsReporter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pid, uptime := ProcessIdentity()
		result := HealthStatus{Status: "ok", PID: pid, UptimeSeconds: uptime}
		if len(checks) > 0 {
			result.Checks = make(map[string]string, len(checks))
		}
		status := http.StatusOK
		for name, check := range checks {
			if name == "" {
				continue
			}
			if check == nil {
				result.Checks[name] = "ok"
				continue
			}
			if err := check(r.Context()); err != nil {
				result.Status = "degraded"
				result.Checks[name] = "failed"
				status = http.StatusServiceUnavailable
				continue
			}
			result.Checks[name] = "ok"
		}
		if reporter != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
			jobs, err := reporter.JobHealth(ctx)
			cancel()
			if err != nil {
				result.JobsError = strings.TrimSpace(err.Error())
				if result.JobsError == "" {
					result.JobsError = "job health unavailable"
				}
				if len(result.JobsError) > 200 {
					result.JobsError = result.JobsError[:200]
				}
			} else {
				result.Jobs = jobs
			}
		}
		_ = response.WriteJSON(w, status, result)
	}
}

// PingReadinessCheck adapts a Pinger into a readiness check.
func PingReadinessCheck(pinger Pinger) HealthCheck {
	return func(ctx context.Context) error {
		if pinger == nil {
			return nil
		}
		return pinger.PingContext(ctx)
	}
}
