package repository

// SoftDeleteMode determines how soft delete filtering is applied.
//
// Architecture role:
//   - Keeps timestamp and boolean soft-delete resources behind the same
//     repository filtering contract.
type SoftDeleteMode string

const (
	// SoftDeleteTimestamp treats non-null deleted_at values as deleted.
	SoftDeleteTimestamp SoftDeleteMode = "timestamp"
	// SoftDeleteBool treats true values as deleted.
	SoftDeleteBool SoftDeleteMode = "bool"
)

// SoftDeleteConfig controls soft delete filtering per entity.
//
// SECURITY-CONTRACT:
// Soft-deleted rows are excluded unless query parsing explicitly sets the
// configured include-deleted flag and the resource permits that behavior.
type SoftDeleteConfig struct {
	Enabled      bool
	Column       string
	Mode         SoftDeleteMode
	IncludeParam string
}

// DefaultSoftDeleteColumn is the conventional timestamp soft-delete column.
const DefaultSoftDeleteColumn = "deleted_at"

// DefaultIncludeDeletedParam is the public query parameter used to bypass
// soft-delete filtering.
const DefaultIncludeDeletedParam = "include_deleted"
