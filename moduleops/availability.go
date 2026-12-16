package moduleops

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

type JobAvailability string

const (
	JobRegistered  JobAvailability = "registered"
	JobDisabled    JobAvailability = "disabled"
	JobUnavailable JobAvailability = "unavailable"
)

var ErrJobUnavailable = errors.New("job execution is unavailable")

type JobPolicy struct {
	Key          string          `json:"key"`
	Availability JobAvailability `json:"availability"`
	ReasonCode   string          `json:"reason_code"`
	Reason       string          `json:"reason"`
}

func (d JobDefinition) Policy() JobPolicy {
	state := d.Availability
	if state == "" {
		state = JobRegistered
	}
	return JobPolicy{Key: d.Key, Availability: state, ReasonCode: d.ReasonCode, Reason: d.Reason}
}
func (d JobDefinition) Executable() bool { return d.Policy().Availability == JobRegistered }
func (p JobPolicy) Validate() error {
	if !stableNamePattern.MatchString(p.Key) {
		return fmt.Errorf("invalid job policy key %q", p.Key)
	}
	switch p.Availability {
	case JobRegistered:
		if p.ReasonCode != "" || p.Reason != "" {
			return fmt.Errorf("registered job %s cannot have an unavailability reason", p.Key)
		}
	case JobDisabled, JobUnavailable:
		if !stableNamePattern.MatchString(p.ReasonCode) || strings.TrimSpace(p.Reason) == "" || len(p.Reason) > 1024 {
			return fmt.Errorf("job %s requires a stable reason code and safe explanation", p.Key)
		}
	default:
		return fmt.Errorf("job %s has invalid availability %q", p.Key, p.Availability)
	}
	return nil
}

// JobCatalogConfig is configured in memory during bootstrap. Only a successful
// owner claim may publish it to persistence.
type JobCatalogConfig interface{ ConfigureJobCatalog([]JobPolicy) error }
type JobCatalogReader interface {
	ListJobPolicies(context.Context) ([]JobPolicy, error)
}

// DisabledJob retains a declared implementation while a feature is disabled.
func DisabledJob(definition JobDefinition, reason string) JobDefinition {
	definition.Availability = JobDisabled
	definition.ReasonCode = "job.configuration_disabled"
	definition.Reason = reason
	return definition
}
