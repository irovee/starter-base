package db

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	base "github.com/irovee/starter-base"
	baseenv "github.com/irovee/starter-base/env"
	"github.com/irovee/starter-base/events"
	eventsaws "github.com/irovee/starter-base/events/aws"
	"github.com/irovee/starter-base/events/modulelifecycle"
	eventsnoop "github.com/irovee/starter-base/events/noop"
	"github.com/irovee/starter-base/httpx"
	"github.com/irovee/starter-base/moduleops"
	moduleopspostgres "github.com/irovee/starter-base/moduleops/postgres"
	"github.com/irovee/starter-base/observability"
	"github.com/irovee/starter-base/serviceclient"
	"gorm.io/gorm"
)

func wireModulePurgeRuntime(ctx context.Context, app *base.App, module base.Module, db *gorm.DB, store *moduleopspostgres.Store) error {
	mode, err := baseenv.LoadRuntimeMode()
	if err != nil {
		return err
	}
	if !mode.RunsBackground() {
		return nil
	}
	provider, ok := module.(modulelifecycle.PurgeManifestProvider)
	if !ok {
		return nil
	}
	manifest := provider.PurgeManifest()
	var eligibility *modulelifecycle.PurgeEligibilityRegistry
	if provider, ok := module.(modulelifecycle.PurgeEligibilityRegistryProvider); ok {
		eligibility = provider.PurgeEligibilityRegistry()
	}
	if err := manifest.ValidateWithEligibility(eligibility); err != nil {
		return fmt.Errorf("module %s purge manifest: %w", module.Name(), err)
	}
	eventProvider, err := purgeEventProvider(ctx, module.Name())
	if err != nil {
		return err
	}
	retentionClient, err := newAuditRetentionClient()
	if err != nil {
		return fmt.Errorf("module %s purge runtime: %w", module.Name(), err)
	}
	host, _ := os.Hostname()
	worker, err := modulelifecycle.NewPurgeWorker(modulelifecycle.PurgeWorkerConfig{
		Name: module.Name() + "-purge", WorkerID: host + ":" + strconv.Itoa(os.Getpid()),
		PollInterval: baseenv.DurationOr("PURGE_POLL_INTERVAL", 12*time.Hour), RetryBackoff: baseenv.DurationOr("PURGE_RETRY_BACKOFF", 5*time.Second),
		ClaimSize: baseenv.IntOr("PURGE_CLAIM_SIZE", 5), BatchSize: baseenv.IntOr("PURGE_BATCH_SIZE", 500), MaxAttempts: baseenv.IntOr("PURGE_MAX_ATTEMPTS", 8),
	}, store, modulelifecycle.PurgeExecutionDependencies{Retention: retentionClient, Eligibility: eligibility})
	if err != nil {
		return err
	}
	dispatcher, err := moduleops.NewOutboxDispatcher(moduleops.OutboxDispatcherConfig{
		Name: module.Name() + "-purge-outbox", WorkerID: host + ":" + strconv.Itoa(os.Getpid()) + ":purge",
		PollInterval: baseenv.DurationOr("PURGE_OUTBOX_POLL_INTERVAL", time.Second), RetryBackoff: baseenv.DurationOr("PURGE_OUTBOX_RETRY_BACKOFF", time.Second),
		BatchSize: baseenv.IntOr("PURGE_OUTBOX_BATCH_SIZE", 25), MaxAttempts: baseenv.IntOr("PURGE_OUTBOX_MAX_ATTEMPTS", 8),
	}, store, eventProvider.Publisher)
	if err != nil {
		return err
	}
	consumer := modulelifecycle.ConsumerService{ServiceName: module.Name() + "-purge-consumer", Consumer: eventProvider.Consumer, Handler: modulelifecycle.Handler{ModuleKey: module.Name(), Manifest: manifest, Eligibility: eligibility, Store: store}}
	readiness := GORMReadiness("postgres", db)
	if err := app.UseBackgroundService(httpx.ReadinessGatedBackgroundService{Service: consumer, Checks: readiness}); err != nil {
		return err
	}
	return app.UseScheduledJobs(module.Name(), worker.JobRegistration(), dispatcher.JobRegistration())
}

func newAuditRetentionClient() (modulelifecycle.AuditRetentionClient, error) {
	auditURL := strings.TrimSpace(os.Getenv("AUDIT_BASE_URL"))
	serviceToken := strings.TrimSpace(os.Getenv("AUDIT_SERVICE_TOKEN"))
	tokenURL := strings.TrimSpace(os.Getenv("AUDIT_TOKEN_URL"))
	clientID := strings.TrimSpace(os.Getenv("AUDIT_CLIENT_ID"))
	clientSecret := os.Getenv("AUDIT_CLIENT_SECRET")
	configuredOAuth := tokenURL != "" || clientID != "" || clientSecret != ""
	if configuredOAuth {
		if auditURL == "" || tokenURL == "" || clientID == "" || clientSecret == "" {
			return modulelifecycle.AuditRetentionClient{}, fmt.Errorf("AUDIT_BASE_URL, AUDIT_TOKEN_URL, AUDIT_CLIENT_ID, and AUDIT_CLIENT_SECRET are required together")
		}
		httpClient := &http.Client{Timeout: baseenv.DurationOr("AUDIT_RETENTION_TIMEOUT", 10*time.Second)}
		tokens, err := serviceclient.NewClientCredentialsTokenSource(serviceclient.ClientCredentialsConfig{TokenURL: tokenURL, ClientID: clientID, ClientSecret: clientSecret, HTTPClient: httpClient})
		if err != nil {
			return modulelifecycle.AuditRetentionClient{}, err
		}
		factory, err := serviceclient.NewFactory(serviceclient.Config{HTTPClient: httpClient, TokenSource: tokens, Targets: []serviceclient.Target{{Name: "audit-retention", BaseURL: auditURL, Audience: strings.TrimSpace(baseenv.String("AUDIT_AUDIENCE", "audit-api")), Scopes: []string{"audit.retention_decision.execute"}}}})
		if err != nil {
			return modulelifecycle.AuditRetentionClient{}, err
		}
		target, err := factory.Client("audit-retention")
		if err != nil {
			return modulelifecycle.AuditRetentionClient{}, err
		}
		return modulelifecycle.AuditRetentionClient{Target: target}, nil
	}
	if auditURL != "" && serviceToken != "" {
		return modulelifecycle.AuditRetentionClient{BaseURL: auditURL, ServiceToken: serviceToken}, nil
	}
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
		return modulelifecycle.AuditRetentionClient{}, fmt.Errorf("Audit client credentials or AUDIT_SERVICE_TOKEN are required")
	}
	return modulelifecycle.AuditRetentionClient{BaseURL: auditURL, ServiceToken: serviceToken}, nil
}

func purgeEventProvider(ctx context.Context, moduleName string) (events.Provider, error) {
	cfg := events.LoadConfigFromEnv()
	queueKey := strings.ToUpper(strings.ReplaceAll(moduleName, "-", "_")) + "_PURGE_EVENT_SQS_QUEUE_URL"
	queueURL := strings.TrimSpace(os.Getenv(queueKey))
	if queueURL == "" {
		queueURL = strings.TrimSpace(os.Getenv("PURGE_EVENT_SQS_QUEUE_URL"))
	}
	production := strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production")
	if cfg.Provider == events.ProviderNoop || strings.TrimSpace(cfg.Provider) == "" {
		if production {
			return events.Provider{}, fmt.Errorf("EVENT_PROVIDER=aws_sns_sqs is required for module %s purge runtime", moduleName)
		}
		return eventsnoop.NewProvider(), nil
	}
	if cfg.Provider != events.ProviderAWSSNSSQS {
		return events.Provider{}, fmt.Errorf("unsupported purge event provider %q", cfg.Provider)
	}
	if queueURL == "" {
		return events.Provider{}, fmt.Errorf("%s or PURGE_EVENT_SQS_QUEUE_URL is required", queueKey)
	}
	cfg.ConsumerEnabled = true
	cfg.SQSQueueURL = queueURL
	return eventsaws.NewProviderFromConfig(ctx, cfg, observability.StdLogger())
}
