// Package reconciliation provides restartable execution and evidence shapes;
// modules define comparison meaning and correction commands.
package reconciliation

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

type Checkpoint struct {
	TenantID, RunID, Partition, Cursor         string
	SourceCount, TargetCount, DiscrepancyCount int64
	SourceDigest, TargetDigest                 string
}
type Discrepancy struct{ Key, Kind, SourceDigest, TargetDigest, CorrectionReference string }
type Result struct {
	NextCursor                 string
	Complete                   bool
	SourceCount, TargetCount   int64
	SourceDigest, TargetDigest string
	Discrepancies              []Discrepancy
}
type Certification struct {
	RunID, Partition, SourceDigest, TargetDigest string
	SourceCount, TargetCount                     int64
	Certified                                    bool
}

type Store interface {
	LoadCheckpoint(context.Context, string, string, string) (Checkpoint, error)
	SaveCheckpoint(context.Context, Checkpoint) error
	AppendDiscrepancies(context.Context, string, string, []Discrepancy) error
	Certify(context.Context, Certification) error
}
type Processor interface {
	ReconcilePartition(context.Context, Checkpoint) (Result, error)
}
type Runner struct {
	store     Store
	processor Processor
}

func NewRunner(store Store, processor Processor) (*Runner, error) {
	if store == nil || processor == nil {
		return nil, errors.New("reconciliation store and processor are required")
	}
	return &Runner{store: store, processor: processor}, nil
}

func (runner *Runner) RunPartition(ctx context.Context, tenantID, runID, partition string) (Certification, error) {
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(runID) == "" || strings.TrimSpace(partition) == "" {
		return Certification{}, errors.New("tenant, run, and partition are required")
	}
	checkpoint, err := runner.store.LoadCheckpoint(ctx, tenantID, runID, partition)
	if err != nil {
		return Certification{}, fmt.Errorf("load reconciliation checkpoint: %w", err)
	}
	for {
		result, err := runner.processor.ReconcilePartition(ctx, checkpoint)
		if err != nil {
			return Certification{}, fmt.Errorf("reconcile partition: %w", err)
		}
		if result.SourceCount < 0 || result.TargetCount < 0 || result.SourceDigest == "" || result.TargetDigest == "" {
			return Certification{}, errors.New("reconciliation result requires non-negative counts and deterministic digests")
		}
		if len(result.Discrepancies) > 0 {
			if err := runner.store.AppendDiscrepancies(ctx, runID, partition, result.Discrepancies); err != nil {
				return Certification{}, err
			}
		}
		checkpoint.SourceCount += result.SourceCount
		checkpoint.TargetCount += result.TargetCount
		checkpoint.DiscrepancyCount += int64(len(result.Discrepancies))
		checkpoint.SourceDigest = mergeDigest(checkpoint.SourceDigest, result.SourceDigest)
		checkpoint.TargetDigest = mergeDigest(checkpoint.TargetDigest, result.TargetDigest)
		checkpoint.Cursor = result.NextCursor
		if err := runner.store.SaveCheckpoint(ctx, checkpoint); err != nil {
			return Certification{}, err
		}
		if !result.Complete {
			continue
		}
		certification := Certification{RunID: runID, Partition: partition, SourceCount: checkpoint.SourceCount, TargetCount: checkpoint.TargetCount, SourceDigest: checkpoint.SourceDigest, TargetDigest: checkpoint.TargetDigest, Certified: checkpoint.SourceCount == checkpoint.TargetCount && checkpoint.SourceDigest == checkpoint.TargetDigest && checkpoint.DiscrepancyCount == 0}
		if err := runner.store.Certify(ctx, certification); err != nil {
			return Certification{}, err
		}
		return certification, nil
	}
}

func mergeDigest(previous, page string) string {
	if previous == "" {
		return page
	}
	return Digest(previous, page)
}

func Digest(parts ...string) string {
	digest := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(digest[:])
}
