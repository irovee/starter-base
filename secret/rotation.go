package secret

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrRotationConflict = errors.New("secret_rotation.conflict")

type RotationRecord struct {
	ID       string
	TenantID string
	Subject  string
	Purpose  string
	Envelope Envelope
	KeyID    string
	Version  int64
}

type RotationTarget interface {
	ListByKeyID(context.Context, string, string, int) ([]RotationRecord, error)
	CompareAndSwapEnvelope(context.Context, RotationRecord, Envelope, string) (bool, error)
	CountByKeyID(context.Context, string) (int64, error)
}

type RotationProgress struct {
	FromKeyID string    `json:"from_key_id"`
	ToKeyID   string    `json:"to_key_id"`
	Scanned   int64     `json:"scanned"`
	Rotated   int64     `json:"rotated"`
	Conflicts int64     `json:"conflicts"`
	Remaining int64     `json:"remaining"`
	LastID    string    `json:"last_id,omitempty"`
	Complete  bool      `json:"complete"`
	UpdatedAt time.Time `json:"updated_at"`
}

type RotationRunner struct {
	Store     *MemoryKeyring
	Target    RotationTarget
	BatchSize int
	Now       func() time.Time
}

// RunUntilComplete performs repeated key-index sweeps. When a sweep reaches
// the UUID cursor end with remaining rows (for example due to a concurrent
// compare-and-swap conflict), it restarts at the beginning. checkpoint is
// called after every committed batch so an operator job can persist progress.
func (r RotationRunner) RunUntilComplete(ctx context.Context, fromKeyID, cursor string, checkpoint func(RotationProgress) error) (RotationProgress, error) {
	var total RotationProgress
	stalledSweeps := 0
	for {
		progress, err := r.RunSweep(ctx, fromKeyID, cursor)
		if err != nil {
			return total, err
		}
		total = mergeRotationProgress(total, progress)
		if checkpoint != nil {
			if err := checkpoint(total); err != nil {
				return total, fmt.Errorf("save rotation checkpoint: %w", err)
			}
		}
		if progress.Complete {
			total.Complete = true
			return total, nil
		}
		if progress.Scanned == 0 {
			cursor = ""
			stalledSweeps++
			if stalledSweeps >= 3 {
				return total, ErrRotationConflict
			}
			continue
		}
		stalledSweeps = 0
		cursor = progress.LastID
	}
}

func mergeRotationProgress(total, batch RotationProgress) RotationProgress {
	if total.FromKeyID == "" {
		total.FromKeyID, total.ToKeyID = batch.FromKeyID, batch.ToKeyID
	}
	total.Scanned += batch.Scanned
	total.Rotated += batch.Rotated
	total.Conflicts += batch.Conflicts
	total.Remaining = batch.Remaining
	total.LastID = batch.LastID
	total.Complete = batch.Complete
	total.UpdatedAt = batch.UpdatedAt
	return total
}

func (r RotationRunner) RunSweep(ctx context.Context, fromKeyID, cursor string) (RotationProgress, error) {
	if r.Store == nil || r.Target == nil || strings.TrimSpace(fromKeyID) == "" || fromKeyID == r.Store.ActiveKeyID() {
		return RotationProgress{}, ErrInvalidKey
	}
	batchSize := r.BatchSize
	if batchSize <= 0 {
		batchSize = 250
	}
	if batchSize > 1000 {
		return RotationProgress{}, errors.New("secret rotation batch size must not exceed 1000")
	}
	progress := RotationProgress{FromKeyID: fromKeyID, ToKeyID: r.Store.ActiveKeyID(), LastID: cursor}
	records, err := r.Target.ListByKeyID(ctx, fromKeyID, cursor, batchSize)
	if err != nil {
		return progress, fmt.Errorf("list rotation batch: %w", err)
	}
	for _, record := range records {
		if err := ctx.Err(); err != nil {
			return progress, err
		}
		progress.Scanned++
		progress.LastID = record.ID
		opened, err := r.Store.OpenBound(ctx, OpenRequest{TenantID: record.TenantID, Subject: record.Subject, Purpose: record.Purpose, Envelope: record.Envelope})
		if err != nil {
			return progress, fmt.Errorf("open rotation record %s: %w", record.ID, err)
		}
		rotated, err := r.Store.Seal(ctx, SealRequest{TenantID: record.TenantID, Subject: record.Subject, Purpose: record.Purpose, Secret: opened})
		if err != nil {
			return progress, fmt.Errorf("seal rotation record %s: %w", record.ID, err)
		}
		updated, err := r.Target.CompareAndSwapEnvelope(ctx, record, rotated, progress.ToKeyID)
		if err != nil {
			return progress, fmt.Errorf("persist rotation record %s: %w", record.ID, err)
		}
		if updated {
			progress.Rotated++
		} else {
			progress.Conflicts++
		}
	}
	remaining, err := r.Target.CountByKeyID(ctx, fromKeyID)
	if err != nil {
		return progress, fmt.Errorf("count rotation remainder: %w", err)
	}
	progress.Remaining = remaining
	progress.Complete = remaining == 0
	if r.Now != nil {
		progress.UpdatedAt = r.Now().UTC()
	} else {
		progress.UpdatedAt = time.Now().UTC()
	}
	return progress, nil
}
