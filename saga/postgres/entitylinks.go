package postgres

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/irovee/starter-base/entityflow"
	"gorm.io/gorm"
)

const (
	entityLinksAddedEvent = "step.entity_links_added"
	maxSagaEntityLinks    = 256
)

type entityLinksHistoryRow struct {
	RunID     string          `gorm:"column:run_id"`
	EventType string          `gorm:"column:event_type"`
	Data      json.RawMessage `gorm:"column:data"`
}

// loadEntityLinks reads only the exact start/link history records. Business
// input/output and arbitrary event payloads are never inspected for identity.
func (s *Store) loadEntityLinks(db *gorm.DB, tenantID string, runID string) ([]entityflow.EntityLink, error) {
	links, err := s.loadEntityLinksForRuns(db, tenantID, []string{runID})
	if err != nil {
		return nil, err
	}
	return links[runID], nil
}

func (s *Store) loadStartEntityLinks(db *gorm.DB, tenantID string, runID string) ([]entityflow.EntityLink, error) {
	var row entityLinksHistoryRow
	if err := db.Table(s.history).
		Select("run_id, event_type, data").
		Where("tenant_id = ? AND run_id = ? AND event_type = ?", tenantID, runID, "run.started").
		Take(&row).Error; err != nil {
		return nil, err
	}
	var data struct {
		Definition  string                  `json:"definition"`
		Version     int                     `json:"version"`
		EntityLinks []entityflow.EntityLink `json:"entity_links"`
	}
	decoder := json.NewDecoder(bytes.NewReader(row.Data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&data); err != nil {
		return nil, fmt.Errorf("decode start entity links for saga %s: %w", runID, err)
	}
	if err := entityflow.ValidateEntityLinks(data.EntityLinks); err != nil {
		return nil, fmt.Errorf("validate start entity links for saga %s: %w", runID, err)
	}
	return data.EntityLinks, nil
}

func (s *Store) loadEntityLinksForRuns(db *gorm.DB, tenantID string, runIDs []string) (map[string][]entityflow.EntityLink, error) {
	result := make(map[string][]entityflow.EntityLink, len(runIDs))
	if len(runIDs) == 0 {
		return result, nil
	}
	var rows []entityLinksHistoryRow
	if err := db.Table(s.history).
		Select("run_id, event_type, data").
		Where("tenant_id = ? AND run_id IN ? AND event_type IN ?", tenantID, runIDs, []string{"run.started", entityLinksAddedEvent}).
		Order("run_id ASC, sequence_id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		var data struct {
			Definition  string                  `json:"definition"`
			Version     int                     `json:"version"`
			EntityLinks []entityflow.EntityLink `json:"entity_links"`
		}
		decoder := json.NewDecoder(bytes.NewReader(row.Data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&data); err != nil {
			return nil, fmt.Errorf("decode %s entity links for saga %s: %w", row.EventType, row.RunID, err)
		}
		if err := entityflow.ValidateEntityLinks(data.EntityLinks); err != nil {
			return nil, fmt.Errorf("validate %s entity links for saga %s: %w", row.EventType, row.RunID, err)
		}
		links := mergeEntityLinks(result[row.RunID], data.EntityLinks)
		if len(links) > maxSagaEntityLinks {
			return nil, fmt.Errorf("saga %s exceeds the entity-link limit", row.RunID)
		}
		result[row.RunID] = links
	}
	return result, nil
}

func mergeEntityLinks(existing []entityflow.EntityLink, additions []entityflow.EntityLink) []entityflow.EntityLink {
	result := append([]entityflow.EntityLink(nil), existing...)
	seen := make(map[string]struct{}, len(existing)+len(additions))
	for _, link := range existing {
		seen[entityLinkKey(link)] = struct{}{}
	}
	for _, link := range additions {
		key := entityLinkKey(link)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, link)
	}
	return result
}

func newEntityLinks(existing []entityflow.EntityLink, proposed []entityflow.EntityLink) []entityflow.EntityLink {
	all := mergeEntityLinks(existing, proposed)
	if len(all) == len(existing) {
		return nil
	}
	return append([]entityflow.EntityLink(nil), all[len(existing):]...)
}

func entityLinkKey(link entityflow.EntityLink) string {
	return link.EntityType + "\x00" + link.EntityID + "\x00" + link.Relation
}

func equalEntityLinks(left, right []entityflow.EntityLink) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
