package moduleops

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type ScheduleScopeBinding struct {
	Type ScheduleScope
	Key  string
}

type RecurringSchedule struct {
	Module        string
	JobKey        string
	ScopeType     ScheduleScope
	ScopeKey      string
	Cron          string
	Timezone      string
	MisfirePolicy MisfirePolicy
	Concurrency   ConcurrencyPolicy
	Jitter        time.Duration
	MaxAttempts   int
	Timeout       time.Duration
	RetryBackoff  time.Duration
	MaxBackoff    time.Duration
	NextRunAt     time.Time
	Disabled      bool
}

type RecurringScheduleStore interface {
	UpsertSchedule(ctx context.Context, schedule RecurringSchedule) error
}

type ScheduleReconciler struct {
	module      string
	definitions []JobDefinition
	store       RecurringScheduleStore
	now         func() time.Time
}

func NewScheduleReconciler(module string, definitions []JobDefinition, store RecurringScheduleStore) (*ScheduleReconciler, error) {
	if strings.TrimSpace(module) == "" {
		return nil, fmt.Errorf("schedule reconciler module is required")
	}
	if store == nil {
		return nil, fmt.Errorf("recurring schedule store is required")
	}
	definitions, err := ResolveJobDefinitions(module, definitions)
	if err != nil {
		return nil, err
	}
	if err := ValidateJobDefinitions(definitions); err != nil {
		return nil, err
	}
	return &ScheduleReconciler{module: module, definitions: definitions, store: store, now: time.Now}, nil
}

// Reconcile materializes declarations idempotently. Tenant and partitioned
// jobs are created only for explicit scope bindings supplied by the owner.
func (reconciler *ScheduleReconciler) Reconcile(ctx context.Context, bindings []ScheduleScopeBinding) error {
	now := reconciler.now().UTC()
	for _, definition := range reconciler.definitions {
		if definition.Schedule == nil || !definition.Executable() {
			continue
		}
		schedule := *definition.Schedule
		scopes := bindingsFor(schedule.Scope, bindings)
		for _, scope := range scopes {
			nextRunAt, err := NextCronOccurrence(schedule.Cron, schedule.Timezone, now)
			if err != nil {
				return fmt.Errorf("job %s next occurrence: %w", definition.Key, err)
			}
			if err := reconciler.store.UpsertSchedule(ctx, RecurringSchedule{
				Module: reconciler.module, JobKey: definition.Key, ScopeType: scope.Type, ScopeKey: scope.Key,
				Cron: schedule.Cron, Timezone: schedule.Timezone, MisfirePolicy: schedule.Misfire,
				Concurrency: definition.Concurrency, Jitter: schedule.Jitter,
				MaxAttempts: definition.Retry.MaxAttempts, NextRunAt: nextRunAt,
				Timeout: definition.Timeout, RetryBackoff: definition.Retry.Backoff, MaxBackoff: definition.Retry.MaxBackoff,
				Disabled: !schedule.Enabled,
			}); err != nil {
				return fmt.Errorf("upsert recurring schedule %s/%s: %w", definition.Key, scope.Key, err)
			}
		}
	}
	return nil
}

func bindingsFor(scope ScheduleScope, bindings []ScheduleScopeBinding) []ScheduleScopeBinding {
	if scope == ScheduleScopeGlobal {
		return []ScheduleScopeBinding{{Type: ScheduleScopeGlobal}}
	}
	result := make([]ScheduleScopeBinding, 0, len(bindings))
	for _, binding := range bindings {
		if binding.Type == scope && strings.TrimSpace(binding.Key) != "" {
			result = append(result, binding)
		}
	}
	return result
}

type cronExpression struct {
	interval                                  time.Duration
	second, minute, hour, day, month, weekday map[int]struct{}
	withSeconds                               bool
}

// NextCronOccurrence supports standard five-field cron expressions and
// six-field expressions whose first field is seconds. It is intentionally
// deterministic and capped to a five-year search horizon.
func NextCronOccurrence(expression, timezone string, after time.Time) (time.Time, error) {
	parsed, err := parseCronExpression(expression)
	if err != nil {
		return time.Time{}, err
	}
	location, err := time.LoadLocation(timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid timezone %q: %w", timezone, err)
	}
	if parsed.interval > 0 {
		return after.Add(parsed.interval).UTC(), nil
	}
	step := time.Minute
	candidate := after.In(location).Truncate(time.Minute).Add(time.Minute)
	if parsed.withSeconds {
		step = time.Second
		candidate = after.In(location).Truncate(time.Second).Add(time.Second)
	}
	limit := candidate.AddDate(5, 0, 0)
	for candidate.Before(limit) {
		if cronMatches(parsed, candidate) {
			return candidate.UTC(), nil
		}
		candidate = candidate.Add(step)
	}
	return time.Time{}, fmt.Errorf("cron expression has no occurrence within five years")
}

func parseCronExpression(expression string) (cronExpression, error) {
	fields := strings.Fields(expression)
	if len(fields) == 2 && fields[0] == "@every" {
		duration, err := time.ParseDuration(fields[1])
		if err != nil || duration <= 0 {
			return cronExpression{}, fmt.Errorf("@every requires a positive Go duration")
		}
		return cronExpression{interval: duration}, nil
	}
	if len(fields) != 5 && len(fields) != 6 {
		return cronExpression{}, fmt.Errorf("cron expression must contain five or six fields")
	}
	withSeconds := len(fields) == 6
	ranges := [][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}
	if withSeconds {
		ranges = [][2]int{{0, 59}, {0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}
	}
	values := make([]map[int]struct{}, len(fields))
	for index, field := range fields {
		parsed, err := parseCronField(field, ranges[index][0], ranges[index][1])
		if err != nil {
			return cronExpression{}, fmt.Errorf("cron field %d: %w", index+1, err)
		}
		values[index] = parsed
	}
	if withSeconds {
		return cronExpression{second: values[0], minute: values[1], hour: values[2], day: values[3], month: values[4], weekday: values[5], withSeconds: true}, nil
	}
	return cronExpression{second: map[int]struct{}{0: {}}, minute: values[0], hour: values[1], day: values[2], month: values[3], weekday: values[4]}, nil
}

func parseCronField(field string, minimum, maximum int) (map[int]struct{}, error) {
	values := map[int]struct{}{}
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, fmt.Errorf("empty value")
		}
		step := 1
		base := part
		if strings.Contains(part, "/") {
			pieces := strings.Split(part, "/")
			if len(pieces) != 2 {
				return nil, fmt.Errorf("invalid step %q", part)
			}
			base = pieces[0]
			parsedStep, err := strconv.Atoi(pieces[1])
			if err != nil || parsedStep < 1 {
				return nil, fmt.Errorf("invalid step %q", pieces[1])
			}
			step = parsedStep
		}
		start, end := minimum, maximum
		switch {
		case base == "*":
		case strings.Contains(base, "-"):
			bounds := strings.Split(base, "-")
			if len(bounds) != 2 {
				return nil, fmt.Errorf("invalid range %q", base)
			}
			var err error
			start, err = strconv.Atoi(bounds[0])
			if err != nil {
				return nil, fmt.Errorf("invalid range %q", base)
			}
			end, err = strconv.Atoi(bounds[1])
			if err != nil {
				return nil, fmt.Errorf("invalid range %q", base)
			}
		default:
			value, err := strconv.Atoi(base)
			if err != nil {
				return nil, fmt.Errorf("invalid value %q", base)
			}
			start, end = value, value
		}
		if start < minimum || end > maximum || start > end {
			return nil, fmt.Errorf("value %q outside %d-%d", base, minimum, maximum)
		}
		for value := start; value <= end; value += step {
			values[value] = struct{}{}
		}
	}
	return values, nil
}

func cronMatches(expression cronExpression, candidate time.Time) bool {
	_, second := expression.second[candidate.Second()]
	_, minute := expression.minute[candidate.Minute()]
	_, hour := expression.hour[candidate.Hour()]
	_, day := expression.day[candidate.Day()]
	_, month := expression.month[int(candidate.Month())]
	_, weekday := expression.weekday[int(candidate.Weekday())]
	return second && minute && hour && day && month && weekday
}
