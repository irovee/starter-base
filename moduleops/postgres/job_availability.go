package postgres

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/irovee/starter-base/moduleops"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *Store) ConfigureJobCatalog(policies []moduleops.JobPolicy) error {
	policies = append([]moduleops.JobPolicy{}, policies...)
	sort.Slice(policies, func(i, j int) bool { return policies[i].Key < policies[j].Key })
	for i, p := range policies {
		if err := p.Validate(); err != nil {
			return err
		}
		if i > 0 && policies[i-1].Key == p.Key {
			return fmt.Errorf("duplicate job policy %s", p.Key)
		}
	}
	raw, err := json.Marshal(policies)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(raw)
	s.catalogMu.Lock()
	defer s.catalogMu.Unlock()
	s.catalogJSON = string(raw)
	s.catalogDigest = hex.EncodeToString(hash[:])
	s.catalogConfigured = true
	return nil
}

func (s *Store) ListJobPolicies(ctx context.Context) ([]moduleops.JobPolicy, error) {
	result := []moduleops.JobPolicy{}
	err := s.dbFor(ctx).Table("background_job_catalog").Select("job_key AS key, availability, reason_code, reason").Where("module_name = ?", s.module).Order("job_key").Scan(&result).Error
	return result, err
}

// acquireCatalogOwner locks ownership, reconciles effective policy and holds
// queued records in the same transaction as claims. A contender never publishes.
func (s *Store) acquireCatalogOwner(ctx context.Context, worker string, now time.Time, lease time.Duration) (bool, error) {
	// A fenced business transaction holds a shared owner lock. Polling must
	// skip it, rather than block that transaction's caller or renewal loop.
	var gate struct {
		Present   bool
		Available bool
	}
	if err := s.dbFor(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM background_worker_owners WHERE module_name=?) AS present, EXISTS(SELECT 1 FROM background_worker_owners WHERE module_name=? FOR UPDATE SKIP LOCKED) AS available`, s.module, s.module).Scan(&gate).Error; err != nil {
		return false, err
	}
	if gate.Present && !gate.Available {
		return false, nil
	}
	var owner struct {
		Generation    int64
		CatalogDigest string
	}
	result := s.dbFor(ctx).Raw(`INSERT INTO background_worker_owners(module_name,worker_id,generation,heartbeat_at,lease_until)
 VALUES(?,?,1,?,?) ON CONFLICT(module_name) DO UPDATE SET
 worker_id=EXCLUDED.worker_id,
 generation=CASE WHEN background_worker_owners.worker_id=EXCLUDED.worker_id AND background_worker_owners.lease_until>EXCLUDED.heartbeat_at THEN background_worker_owners.generation ELSE background_worker_owners.generation+1 END,
 catalog_digest=CASE WHEN background_worker_owners.worker_id=EXCLUDED.worker_id AND background_worker_owners.lease_until>EXCLUDED.heartbeat_at THEN background_worker_owners.catalog_digest ELSE '' END,
 heartbeat_at=EXCLUDED.heartbeat_at,lease_until=EXCLUDED.lease_until
 WHERE background_worker_owners.worker_id=EXCLUDED.worker_id OR background_worker_owners.lease_until<=EXCLUDED.heartbeat_at
 RETURNING generation,catalog_digest`, s.module, worker, now, now.Add(lease)).Scan(&owner)
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 0 {
		return false, nil
	}
	s.catalogMu.RLock()
	configured, raw, digest := s.catalogConfigured, s.catalogJSON, s.catalogDigest
	s.catalogMu.RUnlock()
	if !configured || owner.CatalogDigest == digest {
		return true, nil
	}
	db := s.dbFor(ctx)
	if err := db.Exec(`INSERT INTO background_job_catalog(module_name,job_key,availability,reason_code,reason,owner_generation,updated_at)
 SELECT ?,key,availability,reason_code,reason,?,? FROM jsonb_to_recordset(?::jsonb) AS policy(key text,availability text,reason_code text,reason text)
 ON CONFLICT(module_name,job_key) DO UPDATE SET availability=EXCLUDED.availability,reason_code=EXCLUDED.reason_code,reason=EXCLUDED.reason,owner_generation=EXCLUDED.owner_generation,updated_at=EXCLUDED.updated_at`, s.module, owner.Generation, now, raw).Error; err != nil {
		return false, err
	}
	if err := db.Exec(`INSERT INTO background_job_catalog(module_name,job_key,availability,reason_code,reason,owner_generation,updated_at)
 SELECT DISTINCT module_name,job_key,'unavailable','job.removed','The current runtime no longer declares this job.',?::bigint,?::timestamptz FROM scheduled_jobs WHERE module_name=?
 ON CONFLICT(module_name,job_key) DO NOTHING`, owner.Generation, now, s.module).Error; err != nil {
		return false, err
	}
	if err := db.Exec(`UPDATE background_job_catalog SET availability='unavailable',reason_code='job.removed',reason='The current runtime no longer declares this job.',owner_generation=?,updated_at=? WHERE module_name=? AND job_key NOT IN (SELECT key FROM jsonb_to_recordset(?::jsonb) AS policy(key text))`, owner.Generation, now, s.module, raw).Error; err != nil {
		return false, err
	}
	if err := db.Exec(`UPDATE scheduled_jobs AS job SET execution_held=true,hold_reason=policy.reason_code,operator_revision=job.operator_revision+1,updated_at=? FROM background_job_catalog AS policy WHERE job.module_name=? AND policy.module_name=job.module_name AND policy.job_key=job.job_key AND policy.availability<>'registered' AND job.status IN ('pending','retry','running','disabled') AND (NOT job.execution_held OR job.hold_reason<>policy.reason_code)`, now, s.module).Error; err != nil {
		return false, err
	}
	if err := db.Table("background_worker_owners").Where("module_name = ? AND worker_id = ? AND generation = ?", s.module, worker, owner.Generation).Update("catalog_digest", digest).Error; err != nil {
		return false, err
	}
	return true, nil
}

// Lock the owner before job rows so policy reconciliation and execution commands
// use the same lock order. A missing catalog is explicitly non-executable.
func (s *Store) lockJobCatalog(ctx context.Context) error {
	var row struct{ ModuleName string }
	err := s.dbFor(ctx).Table("background_worker_owners").Select("module_name").Where("module_name = ?", s.module).Clauses(clause.Locking{Strength: "SHARE"}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return moduleops.ErrJobUnavailable
	}
	return err
}
func (s *Store) requireRunnableJob(ctx context.Context, key string) error {
	var row struct{ Availability moduleops.JobAvailability }
	err := s.dbFor(ctx).Table("background_job_catalog").Select("availability").Where("module_name = ? AND job_key = ?", s.module, key).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return moduleops.ErrJobUnavailable
	}
	if err != nil {
		return err
	}
	if row.Availability != moduleops.JobRegistered {
		return moduleops.ErrJobUnavailable
	}
	return nil
}
