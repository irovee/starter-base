package postgres

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/irovee/starter-base/entityflow"
	"github.com/irovee/starter-base/scope"
)

// ListSagaRunsByEntity returns saga runs only when their start or a completed
// step explicitly persisted the requested entity link. Business keys are not
// parsed and saga input/output is never searched.
func (s *Store) ListSagaRunsByEntity(ctx context.Context, tenantID string, ref entityflow.Ref, limit int) ([]entityflow.SagaRunEvidence, error) {
	if _, err := scope.Parse(strings.TrimSpace(tenantID)); err != nil {
		return nil, fmt.Errorf("valid tenant required: %w", err)
	}
	ref.EntityType = strings.TrimSpace(ref.EntityType)
	ref.EntityID = strings.TrimSpace(ref.EntityID)
	if ref.EntityType == "" || ref.EntityID == "" || limit < 1 || limit > 200 {
		return nil, fmt.Errorf("entity reference and bounded limit are required")
	}
	query := fmt.Sprintf(`SELECT run.id AS id, run.definition_name, run.definition_version,
	       run.status, run.error_code, run.updated_at
FROM %s AS run
WHERE run.tenant_id = ? AND EXISTS (
  SELECT 1 FROM %s AS history,
       LATERAL jsonb_array_elements(CASE
         WHEN jsonb_typeof(history.data->'entity_links') = 'array' THEN history.data->'entity_links'
         ELSE '[]'::jsonb END) AS link(value)
  WHERE history.tenant_id = run.tenant_id AND history.run_id = run.id
    AND history.event_type IN ('run.started', 'step.entity_links_added')
    AND link.value->>'entity_type' = ? AND link.value->>'entity_id' = ?
)
ORDER BY run.updated_at DESC, run.id DESC LIMIT ?`, s.runs, s.history)
	type row struct {
		ID                string    `gorm:"column:id"`
		DefinitionName    string    `gorm:"column:definition_name"`
		DefinitionVersion int       `gorm:"column:definition_version"`
		Status            string    `gorm:"column:status"`
		ErrorCode         string    `gorm:"column:error_code"`
		UpdatedAt         time.Time `gorm:"column:updated_at"`
	}
	var rows []row
	if err := s.dbFor(ctx).Raw(query, tenantID, ref.EntityType, ref.EntityID, limit).Scan(&rows).Error; err != nil {
		return nil, err
	}
	runIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		runIDs = append(runIDs, row.ID)
	}
	linksByRun, err := s.loadEntityLinksForRuns(s.dbFor(ctx), tenantID, runIDs)
	if err != nil {
		return nil, err
	}
	evidence := make([]entityflow.SagaRunEvidence, 0, len(rows))
	for _, row := range rows {
		evidence = append(evidence, entityflow.SagaRunEvidence{
			RunID: row.ID, Definition: row.DefinitionName, Version: row.DefinitionVersion,
			EntityLinks: linksByRun[row.ID], Status: row.Status,
			ErrorCode: row.ErrorCode, UpdatedAt: row.UpdatedAt,
		})
	}
	return evidence, nil
}
