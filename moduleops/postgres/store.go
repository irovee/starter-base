package postgres

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/irovee/starter-base/moduleops"
	"github.com/irovee/starter-base/repository"
	"gorm.io/gorm"
)

const defaultLeaseDuration = 30 * time.Second

type Config struct {
	Module               string
	LeaseDuration        time.Duration
	EntityTimelineOutbox EntityTimelineOutboxMapping
}

// EntityTimelineOutboxMapping declares existing module outbox columns that
// differ from the Base moduleops defaults. Payload JSON is always read by its
// exact payload_json column and decoded strictly by the timeline projection.
type EntityTimelineOutboxMapping struct {
	AvailableAtColumn string
	PublishedAtColumn string
	AttemptsColumn    string
}

// Store implements the durable PostgreSQL repositories used by moduleops.
// It reuses a transaction carried in context so business writes, outbox
// records, inbox reservations, and idempotency results commit atomically.
type Store struct {
	catalogMu            sync.RWMutex
	catalogConfigured    bool
	catalogJSON          string
	catalogDigest        string
	db                   *gorm.DB
	module               string
	leaseDuration        time.Duration
	entityTimelineOutbox EntityTimelineOutboxMapping
	now                  func() time.Time
}

func NewStore(db *gorm.DB, config Config) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("module operations database is required")
	}
	config.Module = strings.TrimSpace(config.Module)
	if err := moduleops.ValidateModuleKey(config.Module); err != nil {
		return nil, err
	}
	if config.LeaseDuration < 0 {
		return nil, fmt.Errorf("module operations lease duration cannot be negative")
	}
	if config.LeaseDuration == 0 {
		config.LeaseDuration = defaultLeaseDuration
	}
	columns := config.EntityTimelineOutbox
	if columns.AvailableAtColumn == "" {
		columns.AvailableAtColumn = "available_at"
	}
	if columns.PublishedAtColumn == "" {
		columns.PublishedAtColumn = "published_at"
	}
	if columns.AttemptsColumn == "" {
		columns.AttemptsColumn = "attempts"
	}
	validColumn := regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	for name, value := range map[string]string{
		"availability": columns.AvailableAtColumn,
		"delivery":     columns.PublishedAtColumn,
		"attempts":     columns.AttemptsColumn,
	} {
		if !validColumn.MatchString(value) {
			return nil, fmt.Errorf("invalid entity timeline %s column %q", name, value)
		}
	}
	return &Store{db: db, module: config.Module, leaseDuration: config.LeaseDuration, entityTimelineOutbox: columns, now: time.Now}, nil
}

func (store *Store) dbFor(ctx context.Context) *gorm.DB {
	if tx, ok := repository.GORMTxFromContext(ctx); ok {
		return tx.WithContext(ctx)
	}
	return store.db.WithContext(ctx)
}

func (store *Store) ModuleName() string { return store.module }

func (store *Store) withTx(ctx context.Context, operation func(context.Context, *gorm.DB) error) error {
	if tx, ok := repository.GORMTxFromContext(ctx); ok {
		return operation(ctx, tx.WithContext(ctx))
	}
	return store.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		txContext := repository.ContextWithGORMTx(ctx, tx)
		return operation(txContext, tx.WithContext(txContext))
	})
}

var (
	_ moduleops.SettingsStore              = (*Store)(nil)
	_ moduleops.SettingsWriteStore         = (*Store)(nil)
	_ moduleops.SettingsTransactionStore   = (*Store)(nil)
	_ moduleops.RecurringScheduleStore     = (*Store)(nil)
	_ moduleops.SchedulerStore             = (*Store)(nil)
	_ moduleops.OneOffSchedulerStore       = (*Store)(nil)
	_ moduleops.OutboxWriter               = (*Store)(nil)
	_ moduleops.OutboxStore                = (*Store)(nil)
	_ moduleops.OutboxTerminalFailureStore = (*Store)(nil)
	_ moduleops.InboxStore                 = (*Store)(nil)
	_ moduleops.DeadLetterStore            = (*Store)(nil)
	_ moduleops.DeadLetterTransitionStore  = (*Store)(nil)
	_ moduleops.DeliveryAttemptStore       = (*Store)(nil)
	_ moduleops.IdempotencyStore           = (*Store)(nil)
)
