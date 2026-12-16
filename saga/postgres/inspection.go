package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/events"
	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/repository"
	"github.com/irovee/starter-base/saga"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *Store) ListRuns(ctx context.Context, id string, q saga.InspectionQuery) ([]saga.RecoveryRun, error) {
	if strings.TrimSpace(id) == "" || q.Limit < 1 || q.Limit > 100 {
		return nil, fmt.Errorf("tenant and bounded limit required")
	}
	db := s.dbFor(ctx).Table(s.runs).Where("tenant_id = ?", id)
	if q.Cursor != "" {
		if _, err := uuid.Parse(q.Cursor); err != nil {
			return nil, fmt.Errorf("invalid cursor")
		}
		db = db.Where("id < ?", q.Cursor)
	}
	if q.Status != "" {
		db = db.Where("status = ?", q.Status)
	}
	if q.Definition != "" {
		db = db.Where("definition_name = ?", q.Definition)
	}
	rows := []saga.RecoveryRun{}
	err := db.Select("id, tenant_id, definition_name, definition_version, business_key, status, revision, error_code, created_at, updated_at").Order("id DESC").Limit(q.Limit).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	runIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		runIDs = append(runIDs, row.ID)
	}
	links, err := s.loadEntityLinksForRuns(s.dbFor(ctx), id, runIDs)
	if err != nil {
		return nil, err
	}
	for index := range rows {
		rows[index].EntityLinks = links[rows[index].ID]
	}
	return rows, nil
}
func (s *Store) InspectTrace(ctx context.Context, id string, runID string, after int64, limit int) (saga.Trace, error) {
	if strings.TrimSpace(id) == "" || after < 0 || limit < 1 || limit > 100 {
		return saga.Trace{}, fmt.Errorf("tenant and bounded history required")
	}
	inspection, err := s.InspectRecovery(ctx, id, runID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return saga.Trace{}, saga.ErrInspectionNotFound
	}
	if err != nil {
		return saga.Trace{}, err
	}
	result := saga.Trace{RecoveryInspection: inspection, Events: []saga.TraceEvent{}, Records: []saga.StepRecordReferences{}, RecordCoverage: "incomplete"}
	err = s.dbFor(ctx).Table(s.history).Select("sequence_id, step_key, event_type, occurred_at").Where("tenant_id = ? AND run_id = ? AND sequence_id > ?", id, runID, after).Order("sequence_id").Limit(limit).Scan(&result.Events).Error
	if err != nil {
		return saga.Trace{}, err
	}
	if len(result.Events) == limit {
		result.NextSequence = result.Events[len(result.Events)-1].Sequence
	}
	var records []historyRow
	if err := s.dbFor(ctx).Table(s.history).Where("tenant_id = ? AND run_id = ? AND event_type = ?", id, runID, "step.records_linked").Order("sequence_id").Find(&records).Error; err != nil {
		return saga.Trace{}, err
	}
	covered := make(map[string]bool, len(records))
	for _, row := range records {
		var data struct {
			Records []saga.RecordReference `json:"records"`
		}
		if err := json.Unmarshal(row.Data, &data); err != nil {
			return saga.Trace{}, fmt.Errorf("invalid persisted saga record references: %w", err)
		}
		covered[row.StepKey] = true
		result.Records = append(result.Records, saga.StepRecordReferences{StepKey: row.StepKey, Records: data.Records})
	}
	// Absence is meaningful: legacy handlers have not declared their references.
	complete := len(inspection.Steps) > 0
	for _, step := range inspection.Steps {
		if !covered[step.Key] {
			complete = false
		}
	}
	if complete {
		result.RecordCoverage = "complete"
	}
	return result, nil
}
func (s *Store) CompleteWithRecords(ctx context.Context, work saga.Work, output json.RawMessage, records []saga.RecordReference, links []entityflow.EntityLink, now time.Time) error {
	if len(records) > 100 {
		return fmt.Errorf("a saga step may link at most 100 records")
	}
	if err := entityflow.ValidateEntityLinks(links); err != nil {
		return err
	}
	for _, ref := range records {
		if !prefixPattern.MatchString(ref.Module) || strings.TrimSpace(ref.Resource) == "" || len(ref.Resource) > 160 {
			return fmt.Errorf("invalid saga record owner or resource")
		}
		if _, err := uuid.Parse(ref.RecordID); err != nil {
			return fmt.Errorf("saga record ID must be a UUID")
		}
	}
	return s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		txctx := repository.ContextWithGORMTx(ctx, tx)
		if err := s.Complete(txctx, work, output, now); err != nil {
			return err
		}
		if records != nil {
			if err := s.appendHistory(tx, work.Run.TenantID, work.Run.ID, work.Step.Key, "step.records_linked", map[string]any{"records": records}, now); err != nil {
				return err
			}
		}
		for _, record := range records {
			links = append(links, entityflow.EntityLink{EntityType: record.Module + "." + record.Resource, EntityID: record.RecordID, Relation: "saga_step_record"})
		}
		if err := entityflow.ValidateEntityLinks(links); err != nil {
			return err
		}
		existing, err := s.loadEntityLinks(tx, work.Run.TenantID, work.Run.ID)
		if err != nil {
			return err
		}
		added := newEntityLinks(existing, links)
		if len(added) == 0 {
			return nil
		}
		return s.appendHistory(tx, work.Run.TenantID, work.Run.ID, work.Step.Key, entityLinksAddedEvent, map[string]any{"entity_links": added}, now)
	})
}

func (s *Store) CancelGoverned(ctx context.Context, id string, c saga.CancelCommand, now time.Time) (saga.RecoveryInspection, bool, error) {
	if strings.TrimSpace(id) == "" || strings.TrimSpace(c.ActorID) == "" || strings.TrimSpace(c.Reason) == "" || len(c.Reason) > 1024 || c.ExpectedRevision < 1 {
		return saga.RecoveryInspection{}, false, fmt.Errorf("tenant, actor, reason and revision required")
	}
	if s.outbox == nil {
		return saga.RecoveryInspection{}, false, fmt.Errorf("governed saga commands require an outbox")
	}
	commandUUID, err := uuid.Parse(c.CommandID)
	if err != nil || commandUUID.Version() != 7 {
		return saga.RecoveryInspection{}, false, fmt.Errorf("command ID must be UUIDv7")
	}
	encoded, _ := json.Marshal(c)
	digest := fmt.Sprintf("%x", sha256.Sum256(encoded))
	var result saga.RecoveryInspection
	duplicate := false
	err = s.dbFor(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", id+":"+c.CommandID).Error; err != nil {
			return err
		}
		var existing commandRow
		found := tx.Table(s.commands).Where("tenant_id = ? AND event_id = ?", id, c.CommandID).Take(&existing).Error
		if found == nil {
			if existing.CommandType != "operator_cancel" || existing.CommandDigest != digest || existing.RunID != c.RunID {
				return fmt.Errorf("saga cancellation command conflict")
			}
			duplicate = true
			var err error
			result, err = s.inspectRecovery(tx, id, c.RunID)
			return err
		}
		if !errors.Is(found, gorm.ErrRecordNotFound) {
			return found
		}
		var run runRow
		if err := tx.Table(s.runs).Clauses(clause.Locking{Strength: "UPDATE"}).Where("tenant_id = ? AND id = ?", id, c.RunID).Take(&run).Error; err != nil {
			return err
		}
		if run.Revision != c.ExpectedRevision {
			return fmt.Errorf("saga cancellation revision conflict")
		}
		txctx := repository.ContextWithGORMTx(ctx, tx)
		if _, err := s.Cancel(txctx, id, c.RunID, c.Reason, now); err != nil {
			return err
		}
		if err := tx.Table(s.commands).Create(&commandRow{ID: commandID(id, c.CommandID), TenantID: id, EventID: c.CommandID, RunID: c.RunID, CommandType: "operator_cancel", CommandDigest: digest, CreatedAt: now}).Error; err != nil {
			return err
		}
		if err := s.appendHistory(tx, id, c.RunID, "", "operator.cancel_requested", map[string]any{"actor_id": c.ActorID, "reason": c.Reason, "command_digest": digest}, now); err != nil {
			return err
		}
		if err := s.appendOperatorOutbox(ctx, tx, id, c.RunID, c.CommandID, "cancel", c.ActorID, c.Reason, digest, now); err != nil {
			return err
		}
		var inspectErr error
		result, inspectErr = s.inspectRecovery(tx, id, c.RunID)
		return inspectErr
	})
	return result, duplicate, err
}

// Operator evidence is committed with the state transition and receipt.
func (s *Store) appendOperatorOutbox(ctx context.Context, tx *gorm.DB, id string, runID, commandID, action, actor, reason, digest string, now time.Time) error {
	if s.outbox == nil {
		return fmt.Errorf("governed saga commands require an outbox")
	}
	eventID := "saga:operator:" + id + ":" + commandID
	envelope := events.Envelope{EventID: eventID, EventType: s.module + ".saga.operation.executed", Version: 1, OccurredAt: now.UTC(), TenantID: id, SourceModule: s.module, Data: map[string]any{"run_id": runID, "command_id": commandID, "action": action, "actor_id": actor, "reason": reason, "command_digest": digest}}
	return s.outbox.AddOutbox(repository.ContextWithGORMTx(ctx, tx), moduleops.OutboxRecord{ID: eventID, AggregateID: runID, Envelope: envelope})
}
