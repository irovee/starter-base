package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/scope"
)

// ListOutboxByEntity returns redacted outbox rows whose envelope metadata
// carries the entity identity. Payload envelopes are never returned; only
// routing identity, state, attempts, and timestamps leave the repository.
func (s *Store) ListOutboxByEntity(ctx context.Context, tenantID string, ref entityflow.Ref, limit int) ([]entityflow.OutboxEvidence, error) {
	if _, err := scope.Parse(strings.TrimSpace(tenantID)); err != nil {
		return nil, fmt.Errorf("valid tenant required: %w", err)
	}
	if strings.TrimSpace(ref.EntityType) == "" || strings.TrimSpace(ref.EntityID) == "" {
		return nil, fmt.Errorf("entity_type and entity_id are required")
	}
	if limit < 1 || limit > 200 {
		return nil, fmt.Errorf("limit must be between 1 and 200")
	}
	type row struct {
		OutboxID         string     `gorm:"column:id"`
		EventID          string     `gorm:"column:event_id"`
		EventType        string     `gorm:"column:event_type"`
		ExecutionKind    string     `gorm:"column:execution_kind"`
		JobID            string     `gorm:"column:job_id"`
		WorkflowID       string     `gorm:"column:workflow_id"`
		ExecutionID      string     `gorm:"column:execution_id"`
		ExecutionAttempt int        `gorm:"column:execution_attempt"`
		RelatedJSON      []byte     `gorm:"column:related_entities"`
		Status           string     `gorm:"column:status"`
		Attempts         int        `gorm:"column:attempts"`
		CorrelationID    string     `gorm:"column:correlation_id"`
		AvailableAt      time.Time  `gorm:"column:available_at"`
		PublishedAt      *time.Time `gorm:"column:published_at"`
		CreatedAt        time.Time  `gorm:"column:created_at"`
	}
	rows := make([]row, 0, limit)
	relatedMatch, err := json.Marshal([]entityflow.EntityLink{{EntityType: strings.TrimSpace(ref.EntityType), EntityID: strings.TrimSpace(ref.EntityID)}})
	if err != nil {
		return nil, err
	}
	columns := s.entityTimelineOutbox
	selectSQL := fmt.Sprintf("id, (payload_json::jsonb)->>'event_id' AS event_id, event_type, COALESCE((payload_json::jsonb)->'metadata'->>'entityflow.execution_kind','') AS execution_kind, COALESCE((payload_json::jsonb)->'metadata'->>'entityflow.job_id','') AS job_id, COALESCE((payload_json::jsonb)->'metadata'->>'entityflow.workflow_id','') AS workflow_id, COALESCE((payload_json::jsonb)->'metadata'->>'entityflow.execution_id','') AS execution_id, COALESCE(NULLIF((payload_json::jsonb)->'metadata'->>'entityflow.execution_attempt','')::integer, 0) AS execution_attempt, (payload_json::jsonb)->'metadata'->'entityflow.related_entities' AS related_entities, status, %s AS attempts, (payload_json::jsonb)->>'correlation_id' AS correlation_id, %s AS available_at, %s AS published_at, created_at", columns.AttemptsColumn, columns.AvailableAtColumn, columns.PublishedAtColumn)
	err = s.dbFor(ctx).Table("event_outbox").
		Select(selectSQL).
		Where("tenant_id = ?", strings.TrimSpace(tenantID)).
		Where("((payload_json::jsonb)->'metadata'->>? = ? AND (payload_json::jsonb)->'metadata'->>? = ?) OR (payload_json::jsonb)->'metadata'->'entityflow.related_entities' @> ?::jsonb", "entityflow.entity_type", strings.TrimSpace(ref.EntityType), "entityflow.entity_id", strings.TrimSpace(ref.EntityID), string(relatedMatch)).
		Order("created_at DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	evidence := make([]entityflow.OutboxEvidence, 0, len(rows))
	for _, item := range rows {
		var related []entityflow.EntityLink
		if len(item.RelatedJSON) > 0 && string(item.RelatedJSON) != "null" {
			var decodeErr error
			related, decodeErr = entityflow.DecodeEntityLinks(item.RelatedJSON)
			if decodeErr != nil {
				return nil, fmt.Errorf("decode entityflow related references from outbox %s: %w", item.OutboxID, decodeErr)
			}
		}
		evidence = append(evidence, entityflow.OutboxEvidence{
			OutboxID: item.OutboxID, EventID: item.EventID, EventType: item.EventType,
			ExecutionKind: item.ExecutionKind, JobID: item.JobID, WorkflowID: item.WorkflowID, ExecutionID: item.ExecutionID, ExecutionAttempt: item.ExecutionAttempt, EntityLinks: related,
			Status: item.Status, Attempts: item.Attempts, CorrelationID: item.CorrelationID,
			AvailableAt: item.AvailableAt, PublishedAt: item.PublishedAt, CreatedAt: item.CreatedAt,
		})
	}
	return evidence, nil
}

// ListInboxByEventIDs returns redacted inbox receipts for the given event
// ids. Inbox rows store digests, not envelopes; entity correlation comes
// from the outbox evidence join in entityflow.BuildTimeline.
func (s *Store) ListInboxByEventIDs(ctx context.Context, tenantID string, eventIDs []string) ([]entityflow.InboxEvidence, error) {
	if _, err := scope.Parse(strings.TrimSpace(tenantID)); err != nil {
		return nil, fmt.Errorf("valid tenant required: %w", err)
	}
	if len(eventIDs) == 0 {
		return nil, nil
	}
	type row struct {
		EventID     string     `gorm:"column:event_id"`
		EventType   string     `gorm:"column:event_type"`
		Status      string     `gorm:"column:status"`
		ReceivedAt  time.Time  `gorm:"column:received_at"`
		ProcessedAt *time.Time `gorm:"column:processed_at"`
	}
	rows := make([]row, 0, len(eventIDs))
	err := s.dbFor(ctx).Table("event_inbox").
		Select("event_id, event_type, status, received_at, processed_at").
		Where("tenant_id = ?", strings.TrimSpace(tenantID)).
		Where("event_id IN ?", eventIDs).
		Order("received_at DESC").
		Limit(200).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	evidence := make([]entityflow.InboxEvidence, 0, len(rows))
	for _, item := range rows {
		evidence = append(evidence, entityflow.InboxEvidence{
			EventID: item.EventID, EventType: item.EventType, Status: item.Status,
			ReceivedAt: item.ReceivedAt, ProcessedAt: item.ProcessedAt,
		})
	}
	return evidence, nil
}

// ListDeadLettersByEntity returns redacted terminal-delivery records whose
// stored envelope carries the entity identity.
func (s *Store) ListDeadLettersByEntity(ctx context.Context, tenantID string, ref entityflow.Ref, limit int) ([]entityflow.DeadLetterEvidence, error) {
	if _, err := scope.Parse(strings.TrimSpace(tenantID)); err != nil {
		return nil, fmt.Errorf("valid tenant required: %w", err)
	}
	if strings.TrimSpace(ref.EntityType) == "" || strings.TrimSpace(ref.EntityID) == "" {
		return nil, fmt.Errorf("entity_type and entity_id are required")
	}
	if limit < 1 || limit > 200 {
		return nil, fmt.Errorf("limit must be between 1 and 200")
	}
	type row struct {
		ID               string    `gorm:"column:id"`
		EventID          string    `gorm:"column:event_id"`
		EventType        string    `gorm:"column:event_type"`
		Group            string    `gorm:"column:queue_family"`
		ExecutionKind    string    `gorm:"column:execution_kind"`
		JobID            string    `gorm:"column:job_id"`
		WorkflowID       string    `gorm:"column:workflow_id"`
		ExecutionID      string    `gorm:"column:execution_id"`
		ExecutionAttempt int       `gorm:"column:execution_attempt"`
		RelatedJSON      []byte    `gorm:"column:related_entities"`
		CreatedAt        time.Time `gorm:"column:created_at"`
	}
	rows := make([]row, 0, limit)
	// queue_family identifies the originating family; consumer_group names the
	// exact group. Family is the stable redacted detail.
	relatedMatch, err := json.Marshal([]entityflow.EntityLink{{EntityType: strings.TrimSpace(ref.EntityType), EntityID: strings.TrimSpace(ref.EntityID)}})
	if err != nil {
		return nil, err
	}
	err = s.dbFor(ctx).Table("event_dead_letters").
		Select("id, (envelope_json::jsonb)->>'event_id' AS event_id, (envelope_json::jsonb)->>'event_type' AS event_type, queue_family, COALESCE((envelope_json::jsonb)->'metadata'->>'entityflow.execution_kind','') AS execution_kind, COALESCE((envelope_json::jsonb)->'metadata'->>'entityflow.job_id','') AS job_id, COALESCE((envelope_json::jsonb)->'metadata'->>'entityflow.workflow_id','') AS workflow_id, COALESCE((envelope_json::jsonb)->'metadata'->>'entityflow.execution_id','') AS execution_id, COALESCE(NULLIF((envelope_json::jsonb)->'metadata'->>'entityflow.execution_attempt','')::integer, 0) AS execution_attempt, (envelope_json::jsonb)->'metadata'->'entityflow.related_entities' AS related_entities, created_at").
		Where("tenant_id = ?", strings.TrimSpace(tenantID)).
		Where("((envelope_json::jsonb)->'metadata'->>? = ? AND (envelope_json::jsonb)->'metadata'->>? = ?) OR (envelope_json::jsonb)->'metadata'->'entityflow.related_entities' @> ?::jsonb", "entityflow.entity_type", strings.TrimSpace(ref.EntityType), "entityflow.entity_id", strings.TrimSpace(ref.EntityID), string(relatedMatch)).
		Order("created_at DESC").
		Limit(limit).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	evidence := make([]entityflow.DeadLetterEvidence, 0, len(rows))
	for _, item := range rows {
		var related []entityflow.EntityLink
		if len(item.RelatedJSON) > 0 && string(item.RelatedJSON) != "null" {
			var decodeErr error
			related, decodeErr = entityflow.DecodeEntityLinks(item.RelatedJSON)
			if decodeErr != nil {
				return nil, fmt.Errorf("decode entityflow related references from dead letter %s: %w", item.ID, decodeErr)
			}
		}
		evidence = append(evidence, entityflow.DeadLetterEvidence{
			ID: item.ID, EventID: item.EventID, EventType: item.EventType,
			Group: item.Group, ExecutionKind: item.ExecutionKind, JobID: item.JobID, WorkflowID: item.WorkflowID, ExecutionID: item.ExecutionID, ExecutionAttempt: item.ExecutionAttempt,
			EntityLinks: related, CreatedAt: item.CreatedAt,
		})
	}
	return evidence, nil
}
