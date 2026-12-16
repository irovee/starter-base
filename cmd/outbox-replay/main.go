package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	basedb "github.com/irovee/starter-base/db"
	"github.com/irovee/starter-base/moduleops"
	moduleopspostgres "github.com/irovee/starter-base/moduleops/postgres"
)

func main() {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("OUTBOX_REPLAY_MODE")), "new-command-id") {
		fmt.Println(uuid.Must(uuid.NewV7()).String())
		return
	}
	settings, err := basedb.LoadStandardPostgresRuntimeSettings(basedb.StandardPostgresRuntimeLoadOptions{RequiredHint: "MODULE_DB_DSN is required", DSNEnvKeys: []string{"MODULE_DB_DSN"}, RequireDSN: true})
	if err != nil {
		log.Fatal(err)
	}
	db, err := basedb.OpenPostgres(settings.RuntimePostgresDSN(), false, settings.RuntimePostgresRequiredHint())
	if err != nil {
		log.Fatal(err)
	}
	store, err := moduleopspostgres.NewStore(db, moduleopspostgres.Config{Module: required("OUTBOX_REPLAY_MODULE")})
	if err != nil {
		log.Fatal(err)
	}
	mode := strings.ToLower(strings.TrimSpace(os.Getenv("OUTBOX_REPLAY_MODE")))
	if mode == "inspect" {
		rows, inspectErr := store.InspectPublishedOutbox(context.Background(), required("OUTBOX_REPLAY_TENANT_ID"), required("OUTBOX_REPLAY_EVENT_TYPE"), strings.TrimSpace(os.Getenv("OUTBOX_REPLAY_CORRELATION_ID")))
		if inspectErr != nil {
			log.Fatal(inspectErr)
		}
		encoded, _ := json.Marshal(rows)
		fmt.Println(string(encoded))
		return
	}
	when, err := time.Parse(time.RFC3339Nano, required("OUTBOX_REPLAY_OCCURRED_AT"))
	if err != nil {
		log.Fatal(err)
	}
	command := moduleops.PublishedOutboxReplay{OutboxID: required("OUTBOX_REPLAY_OUTBOX_ID"), ModuleName: required("OUTBOX_REPLAY_MODULE"), TenantID: required("OUTBOX_REPLAY_TENANT_ID"), ExpectedEnvelopeDigest: required("OUTBOX_REPLAY_EXPECTED_ENVELOPE_DIGEST"), CommandID: required("OUTBOX_REPLAY_COMMAND_ID"), ActorID: required("OUTBOX_REPLAY_ACTOR_ID"), Reason: required("OUTBOX_REPLAY_REASON"), CorrelationID: required("OUTBOX_REPLAY_CORRELATION_ID"), SourceEvidenceID: required("OUTBOX_REPLAY_SOURCE_EVIDENCE_ID"), OccurredAt: when.UTC()}
	var receipt moduleops.PublishedOutboxReplayReceipt
	if mode == "schedule-pending" {
		receipt, err = store.SchedulePendingOutbox(context.Background(), command)
	} else {
		receipt, err = store.ReplayPublishedOutbox(context.Background(), command)
	}
	if err != nil {
		log.Fatal(err)
	}
	encoded, _ := json.Marshal(receipt)
	fmt.Println(string(encoded))
}

func required(key string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		log.Fatalf("%s is required", key)
	}
	return value
}
