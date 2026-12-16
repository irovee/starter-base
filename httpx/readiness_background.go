package httpx

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

// ReadinessGatedBackgroundService starts a background service only after all
// declared dependency checks succeed.
//
// Use this for workers whose tables, queues, or provider dependencies must be
// ready before polling begins. A failed gate is a startup failure; it is not a
// retry loop, so a missing migration cannot create a hot database poll loop.
type ReadinessGatedBackgroundService struct {
	Service BackgroundService
	Checks  map[string]HealthCheck
}

func (s ReadinessGatedBackgroundService) Name() string {
	if s.Service == nil {
		return ""
	}
	return strings.TrimSpace(s.Service.Name())
}

func (s ReadinessGatedBackgroundService) Run(ctx context.Context) error {
	if s.Service == nil {
		return fmt.Errorf("background service is required")
	}
	if err := ValidateReadinessChecks(s.Checks); err != nil {
		return fmt.Errorf("background service %s readiness contract: %w", s.Name(), err)
	}

	names := make([]string, 0, len(s.Checks))
	for name := range s.Checks {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		check := s.Checks[name]
		if check == nil {
			continue
		}
		if err := check(ctx); err != nil {
			return fmt.Errorf("background service %s readiness check %s failed: %w", s.Name(), name, err)
		}
	}
	return s.Service.Run(ctx)
}
