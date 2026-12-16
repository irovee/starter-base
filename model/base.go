package model

import "time"

// BaseModel provides common audit fields for domain models.
//
// Architecture role:
//   - Keeps audit column names consistent across generated and hand-written
//     modules.
//   - Provides the minimum shared persistence fields that repositories can
//     populate without knowing domain-specific model shapes.
//
// Composition contract:
//   - Domain models should embed BaseModel when they need standard create/update
//     audit timestamps or user identifiers.
//   - Tenant ownership, primary keys, and soft-delete fields are intentionally
//     configured separately through metadata and repository config; do not infer
//     them from BaseModel alone.
//
// AI-MAINTENANCE-NOTE:
// Keep this type small. Adding tenant, authorization, or relation behavior here
// couples every generated model to concerns that are already owned by metadata,
// repositories, services, and policies.
type BaseModel struct {
	CreatedAt time.Time `gorm:"not null"`
	UpdatedAt time.Time `gorm:"not null"`
	CreatedBy string    `gorm:"size:64"`
	UpdatedBy string    `gorm:"size:64"`
}
