package realtime

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"
)

const DefaultQueueSize = 32

type Envelope struct {
	Type       string `json:"type"`
	TenantID   string `json:"tenant_id"`
	Topic      string `json:"topic"`
	EventID    string `json:"event_id"`
	OccurredAt string `json:"occurred_at"`
	Payload    any    `json:"payload"`
}

type Connection struct {
	ID       string
	TenantID string
	ActorID  string
	out      chan Envelope
}

func (c *Connection) Messages() <-chan Envelope {
	if c == nil {
		return nil
	}
	return c.out
}

type Registry struct {
	mu        sync.RWMutex
	queueSize int
	conns     map[string]*Connection
	topics    map[string]map[string]*Connection
}

func NewRegistry(queueSize int) *Registry {
	if queueSize <= 0 {
		queueSize = DefaultQueueSize
	}
	return &Registry{
		queueSize: queueSize,
		conns:     make(map[string]*Connection),
		topics:    make(map[string]map[string]*Connection),
	}
}

func (r *Registry) Register(tenantID string, actorID string) (*Connection, error) {
	tenantID = strings.TrimSpace(tenantID)
	actorID = strings.TrimSpace(actorID)
	if tenantID == "" || actorID == "" {
		return nil, ErrMissingScope
	}
	conn := &Connection{
		ID:       newID(),
		TenantID: tenantID,
		ActorID:  actorID,
		out:      make(chan Envelope, r.queueSize),
	}
	r.mu.Lock()
	r.conns[conn.ID] = conn
	r.mu.Unlock()
	return conn, nil
}

func (r *Registry) Unregister(connectionID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	conn, ok := r.conns[connectionID]
	if !ok {
		return
	}
	delete(r.conns, connectionID)
	for topic, conns := range r.topics {
		delete(conns, conn.ID)
		if len(conns) == 0 {
			delete(r.topics, topic)
		}
	}
	close(conn.out)
}

func (r *Registry) Subscribe(conn *Connection, topic string) error {
	if conn == nil {
		return ErrMissingScope
	}
	if err := ValidateTopic(topic); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.conns[conn.ID]; !ok {
		return ErrConnectionClosed
	}
	if r.topics[topic] == nil {
		r.topics[topic] = make(map[string]*Connection)
	}
	r.topics[topic][conn.ID] = conn
	return nil
}

func (r *Registry) Publish(ctx context.Context, env Envelope) (int, error) {
	if err := ValidateEnvelope(env); err != nil {
		return 0, err
	}
	r.mu.RLock()
	conns := make([]*Connection, 0, len(r.topics[env.Topic]))
	for _, conn := range r.topics[env.Topic] {
		if conn.TenantID == env.TenantID {
			conns = append(conns, conn)
		}
	}
	r.mu.RUnlock()
	sent := 0
	for _, conn := range conns {
		select {
		case <-ctx.Done():
			return sent, ctx.Err()
		case conn.out <- env:
			sent++
		default:
			r.Unregister(conn.ID)
		}
	}
	return sent, nil
}

func NewEnvelope(eventType string, tenantID string, topic string, payload any) Envelope {
	return Envelope{
		Type:       strings.TrimSpace(eventType),
		TenantID:   strings.TrimSpace(tenantID),
		Topic:      strings.TrimSpace(topic),
		EventID:    newID(),
		OccurredAt: time.Now().UTC().Format(time.RFC3339),
		Payload:    payload,
	}
}

func ValidateEnvelope(env Envelope) error {
	if strings.TrimSpace(env.Type) == "" || strings.TrimSpace(env.TenantID) == "" || strings.TrimSpace(env.EventID) == "" || strings.TrimSpace(env.OccurredAt) == "" {
		return ErrInvalidEnvelope
	}
	return ValidateTopic(env.Topic)
}

func ValidateTopic(topic string) error {
	topic = strings.TrimSpace(topic)
	parts := strings.Split(topic, ".")
	if len(parts) < 3 {
		return ErrInvalidTopic
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" || strings.ContainsAny(part, " \t\n\r*") {
			return ErrInvalidTopic
		}
	}
	return nil
}

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return time.Now().UTC().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(b[:])
}
