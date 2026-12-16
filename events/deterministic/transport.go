package deterministic

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/irovee/starter-base/events"
)

type FamilyConfig struct {
	Name              string
	ConsumerGroup     string
	Routes            []events.Contract
	VisibilityTimeout time.Duration
	MaxReceiveCount   int
	RetryDelays       []time.Duration
	AttemptSink       AttemptSink
	RedriveSink       RedriveSink
}

type AttemptStatus string

const (
	AttemptFailed       AttemptStatus = "FAILED"
	AttemptDelivered    AttemptStatus = "DELIVERED"
	AttemptDeadLettered AttemptStatus = "DEAD_LETTERED"
	AttemptSuperseded   AttemptStatus = "SUPERSEDED"
)

type AttemptEvidence struct {
	ConsumerGroup, QueueFamily string
	Envelope                   events.Envelope
	Attempt                    int
	Status                     AttemptStatus
	LastError                  string
	RecordedAt                 time.Time
	NextAttemptAt              *time.Time
}

type AttemptSink interface {
	RecordAttempt(context.Context, AttemptEvidence) error
}
type AttemptSinkFunc func(context.Context, AttemptEvidence) error

func (f AttemptSinkFunc) RecordAttempt(ctx context.Context, evidence AttemptEvidence) error {
	return f(ctx, evidence)
}

type Delivery struct {
	Envelope       events.Envelope
	ReceiveCount   int
	VisibleAt      time.Time
	Receipt        string
	LastError      string
	RedriveAt      time.Time
	RedrivePending bool
}

// RedriveEvidence is the exact deterministic delivery state presented to a
// durable adapter before the delivery becomes visible on the dead-letter
// consumer. ReceiveCount counts business-handler deliveries, not persistence
// retries.
type RedriveEvidence struct {
	QueueFamily  string
	Envelope     events.Envelope
	ReceiveCount int
	LastError    string
	FailedAt     time.Time
}

// RedriveSink durably accepts a max-attempt delivery. Returning an error keeps
// the delivery redrive-pending so a restarted consumer can retry persistence
// without invoking the business handler again.
type RedriveSink interface {
	RecordRedrive(context.Context, RedriveEvidence) error
}

type RedriveSinkFunc func(context.Context, RedriveEvidence) error

func (f RedriveSinkFunc) RecordRedrive(ctx context.Context, evidence RedriveEvidence) error {
	return f(ctx, evidence)
}

type family struct {
	cfg         FamilyConfig
	pending     []Delivery
	dead        []Delivery
	notify      chan struct{}
	nextReceipt uint64
}

// Transport is an in-memory, virtual-time implementation of the production
// Publisher/Consumer ports. Queue families have independent retry and poison
// state, and every publish clones the exact serialized envelope.
type Transport struct {
	mu       sync.Mutex
	now      time.Time
	families map[string]*family
}

func New(start time.Time, configs ...FamilyConfig) (*Transport, error) {
	if start.IsZero() {
		return nil, fmt.Errorf("deterministic transport start time is required")
	}
	t := &Transport{now: start.UTC(), families: map[string]*family{}}
	for _, cfg := range configs {
		if cfg.Name == "" || cfg.VisibilityTimeout <= 0 || cfg.MaxReceiveCount < 1 {
			return nil, fmt.Errorf("family requires name, visibility timeout and max receive count")
		}
		if cfg.ConsumerGroup == "" {
			cfg.ConsumerGroup = cfg.Name
		}
		if len(cfg.RetryDelays) > 0 {
			if len(cfg.RetryDelays) != cfg.MaxReceiveCount {
				return nil, fmt.Errorf("family %q retry delay count must equal max receive count", cfg.Name)
			}
			for _, delay := range cfg.RetryDelays {
				if delay <= 0 {
					return nil, fmt.Errorf("family %q retry delays must be positive", cfg.Name)
				}
			}
		}
		if _, ok := t.families[cfg.Name]; ok {
			return nil, fmt.Errorf("duplicate family %q", cfg.Name)
		}
		t.families[cfg.Name] = &family{cfg: cfg, notify: make(chan struct{}, 1)}
	}
	return t, nil
}

func (t *Transport) Publisher() events.Publisher { return events.PublisherFunc(t.Publish) }
func (t *Transport) Consumer(name string) events.Consumer {
	return events.ConsumerFunc(func(ctx context.Context, h events.Handler) error { return t.consume(ctx, name, false, h) })
}
func (t *Transport) DeadLetterConsumer(name string) events.Consumer {
	return events.ConsumerFunc(func(ctx context.Context, h events.Handler) error { return t.consume(ctx, name, true, h) })
}

func (t *Transport) Publish(_ context.Context, envelope events.Envelope) error {
	raw, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	var exact events.Envelope
	if err = json.Unmarshal(raw, &exact); err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, f := range t.families {
		if matches(f.cfg.Routes, exact) {
			f.nextReceipt++
			f.pending = append(f.pending, Delivery{Envelope: exact, VisibleAt: t.now, Receipt: fmt.Sprintf("%s-%d", f.cfg.Name, f.nextReceipt)})
			signal(f.notify)
		}
	}
	return nil
}

func matches(routes []events.Contract, e events.Envelope) bool {
	for _, r := range routes {
		if r.SourceModule == e.SourceModule && r.EventType == e.EventType && r.Version == e.Version {
			return true
		}
	}
	return false
}
func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (t *Transport) consume(ctx context.Context, name string, dead bool, handler events.Handler) error {
	if handler == nil {
		return fmt.Errorf("handler is required")
	}
	for {
		d, ok, err := t.take(ctx, name, dead)
		if err != nil {
			return err
		}
		if !ok {
			t.mu.Lock()
			f := t.families[name]
			t.mu.Unlock()
			if f == nil {
				return fmt.Errorf("unknown queue family %q", name)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-f.notify:
				continue
			}
		}
		if err := handler.Handle(ctx, d.Envelope); err != nil {
			if dead {
				t.requeueDead(name, d)
			} else {
				next := t.retryAt(name, d.ReceiveCount)
				if sinkErr := t.recordAttempt(ctx, name, d, AttemptFailed, err.Error(), next); sinkErr != nil {
					return sinkErr
				}
				if markErr := t.markFailure(name, d.Receipt, err, next); markErr != nil {
					return markErr
				}
			}
			continue
		}
		if !dead {
			if err := t.recordAttempt(ctx, name, d, AttemptDelivered, "", nil); err != nil {
				return err
			}
			t.ack(name, d.Receipt)
		}
	}
}

func (t *Transport) ack(name, receipt string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if f := t.families[name]; f != nil {
		for i := range f.pending {
			if f.pending[i].Receipt == receipt {
				f.pending = append(f.pending[:i], f.pending[i+1:]...)
				return
			}
		}
	}
}

func (t *Transport) take(ctx context.Context, name string, dead bool) (Delivery, bool, error) {
	t.mu.Lock()
	f := t.families[name]
	if f == nil {
		t.mu.Unlock()
		return Delivery{}, false, fmt.Errorf("unknown queue family %q", name)
	}
	q := &f.pending
	if dead {
		q = &f.dead
	}
	for i := range *q {
		if !(*q)[i].VisibleAt.After(t.now) {
			d := (*q)[i]
			*q = append((*q)[:i], (*q)[i+1:]...)
			if !dead && (d.RedrivePending || d.ReceiveCount >= f.cfg.MaxReceiveCount) {
				if d.RedriveAt.IsZero() {
					d.RedriveAt = t.now
				}
				d.RedrivePending = true
				evidence := RedriveEvidence{QueueFamily: name, Envelope: d.Envelope, ReceiveCount: d.ReceiveCount, LastError: d.LastError, FailedAt: d.RedriveAt}
				sink := f.cfg.RedriveSink
				t.mu.Unlock()
				if sink != nil {
					if err := sink.RecordRedrive(ctx, evidence); err != nil {
						t.requeueRedrive(name, d)
						return Delivery{}, false, fmt.Errorf("persist redrive for queue family %s: %w", name, err)
					}
					if err := t.recordAttempt(ctx, name, d, AttemptDeadLettered, d.LastError, nil); err != nil {
						t.requeueRedrive(name, d)
						return Delivery{}, false, fmt.Errorf("persist terminal checkpoint for queue family %s: %w", name, err)
					}
				}
				t.mu.Lock()
				if current := t.families[name]; current != nil {
					d.RedrivePending = false
					d.VisibleAt = t.now
					current.dead = append(current.dead, d)
					signal(current.notify)
				}
				t.mu.Unlock()
				return Delivery{}, false, nil
			}
			d.ReceiveCount++
			d.VisibleAt = t.now.Add(f.cfg.VisibilityTimeout)
			if !dead {
				f.pending = append(f.pending, d)
			}
			t.mu.Unlock()
			return d, true, nil
		}
	}
	t.mu.Unlock()
	return Delivery{}, false, nil
}

func (t *Transport) markFailure(name, receipt string, failure error, next *time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.families[name]
	if f == nil {
		return fmt.Errorf("unknown queue family %q", name)
	}
	for i := range f.pending {
		if f.pending[i].Receipt == receipt {
			f.pending[i].LastError = failure.Error()
			if next != nil {
				f.pending[i].VisibleAt = next.UTC()
			}
			return nil
		}
	}
	return fmt.Errorf("delivery receipt %q is no longer pending", receipt)
}

func (t *Transport) retryAt(name string, attempt int) *time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	f := t.families[name]
	if f == nil || len(f.cfg.RetryDelays) == 0 || attempt < 1 || attempt > len(f.cfg.RetryDelays) {
		return nil
	}
	next := t.now.Add(f.cfg.RetryDelays[attempt-1]).UTC()
	return &next
}

func (t *Transport) recordAttempt(ctx context.Context, name string, d Delivery, status AttemptStatus, lastError string, next *time.Time) error {
	t.mu.Lock()
	f := t.families[name]
	if f == nil {
		t.mu.Unlock()
		return fmt.Errorf("unknown queue family %q", name)
	}
	sink, group, now := f.cfg.AttemptSink, f.cfg.ConsumerGroup, t.now.UTC()
	t.mu.Unlock()
	if sink == nil {
		return nil
	}
	return sink.RecordAttempt(ctx, AttemptEvidence{ConsumerGroup: group, QueueFamily: name, Envelope: d.Envelope, Attempt: d.ReceiveCount, Status: status, LastError: lastError, RecordedAt: now, NextAttemptAt: next})
}

// DeliverOnce runs one delivery through the Base queue path for bounded workers
// and deterministic recovery evidence.
func (t *Transport) DeliverOnce(ctx context.Context, name string, handler events.Handler) (bool, error) {
	d, ok, err := t.take(ctx, name, false)
	if err != nil || !ok {
		return ok, err
	}
	if err := handler.Handle(ctx, d.Envelope); err != nil {
		next := t.retryAt(name, d.ReceiveCount)
		if sinkErr := t.recordAttempt(ctx, name, d, AttemptFailed, err.Error(), next); sinkErr != nil {
			return true, sinkErr
		}
		return true, t.markFailure(name, d.Receipt, err, next)
	}
	if err := t.recordAttempt(ctx, name, d, AttemptDelivered, "", nil); err != nil {
		return true, err
	}
	t.ack(name, d.Receipt)
	return true, nil
}

func (t *Transport) requeueRedrive(name string, d Delivery) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if f := t.families[name]; f != nil {
		d.VisibleAt = t.now
		f.pending = append(f.pending, d)
		signal(f.notify)
	}
}

func (t *Transport) requeueDead(name string, d Delivery) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if f := t.families[name]; f != nil {
		f.dead = append(f.dead, d)
		signal(f.notify)
	}
}

// Advance moves virtual time and makes expired visibility leases replayable.
func (t *Transport) Advance(delta time.Duration) error {
	if delta < 0 {
		return fmt.Errorf("cannot reverse virtual time")
	}
	t.mu.Lock()
	t.now = t.now.Add(delta)
	for _, f := range t.families {
		signal(f.notify)
	}
	t.mu.Unlock()
	return nil
}

// Snapshot returns deterministic, non-mutating queue evidence.
func (t *Transport) Snapshot() map[string]struct{ Pending, Dead int } {
	t.mu.Lock()
	defer t.mu.Unlock()
	keys := make([]string, 0, len(t.families))
	for k := range t.families {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := map[string]struct{ Pending, Dead int }{}
	for _, k := range keys {
		f := t.families[k]
		out[k] = struct{ Pending, Dead int }{len(f.pending), len(f.dead)}
	}
	return out
}
