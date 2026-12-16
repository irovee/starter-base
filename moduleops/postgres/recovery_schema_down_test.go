package postgres

import (
	"errors"
	"strings"
	"testing"

	"github.com/irovee/starter-base/dbtest"
	"github.com/irovee/starter-base/moduleops"
)

func TestPostgreSQL18RecoveryEvidenceDownFailsClosed(t *testing.T) {
	pg := dbtest.StartPostgres(t, dbtest.WithDatabase("base_recovery_down_safety"), dbtest.WithPostgresImage("postgres:18-alpine"))
	up, down := moduleops.PostgresSchemaUp(), moduleops.PostgresSchemaDown()

	pg.ExecSQL(t, up)
	assertBaseRecoverySchemaBoundaries(t, pg)
	pg.ExecSQL(t, down)
	assertBaseRecoveryTables(t, pg, false)
	pg.ExecSQL(t, down)
	assertBaseRecoveryTables(t, pg, false)
	pg.ExecSQL(t, up)

	insertBaseRecoveryAttempt(t, pg, "attempt-only")
	assertBaseRecoveryDownRejected(t, pg, down, "transport_delivery_attempts", "moduleops recovery rollback blocked: transport_delivery_attempts contains evidence")
	pg.ExecSQL(t, `DELETE FROM transport_delivery_attempts`)

	insertBaseRecoveryCheckpoint(t, pg, "checkpoint-only")
	assertBaseRecoveryDownRejected(t, pg, down, "transport_delivery_checkpoints", "moduleops recovery rollback blocked: transport_delivery_checkpoints contains evidence")
	pg.ExecSQL(t, `DELETE FROM transport_delivery_checkpoints`)

	insertBaseReplayReceipt(t, pg)
	assertBaseRecoveryDownRejected(t, pg, down, "event_dead_letters", "moduleops replay receipt rollback blocked: event_dead_letters contains accepted replay evidence")
	pg.ExecSQL(t, `DELETE FROM event_dead_letters`)

	pg.ExecSQL(t, down)
	assertBaseRecoveryTables(t, pg, false)
	pg.ExecSQL(t, up)
	assertBaseRecoveryTables(t, pg, true)
	assertBaseRecoverySchemaBoundaries(t, pg)
}

func insertBaseReplayReceipt(t *testing.T, pg *dbtest.PostgresDB) {
	t.Helper()
	pg.ExecSQL(t, `INSERT INTO event_dead_letters
        (id,module_name,consumer_group,queue_family,tenant_id,envelope_json,envelope_digest,payload_digest,attempts,error_digest,failed_at,reconciliation_event_id,replay_command_id,replay_command_digest,replay_actor_id,replay_reason,replay_correlation_id,replayed_at)
        VALUES ('dead-replayed','base','group','family','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','{}'::jsonb,repeat('a',64),repeat('b',64),1,repeat('c',64),now(),'reconcile-1','command-1',repeat('d',64),'service-1','verified','corr-1',now())`)
}

func insertBaseRecoveryAttempt(t *testing.T, pg *dbtest.PostgresDB, eventID string) {
	t.Helper()
	pg.ExecSQL(t, `INSERT INTO transport_delivery_attempts
        (module_name,tenant_id,consumer_group,queue_family,event_id,envelope_digest,payload_digest,attempt,status,error_digest,recorded_at)
        VALUES ('base','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','group','family','`+eventID+`',repeat('a',64),repeat('b',64),1,'FAILED',repeat('c',64),now())`)
}

func insertBaseRecoveryCheckpoint(t *testing.T, pg *dbtest.PostgresDB, eventID string) {
	t.Helper()
	pg.ExecSQL(t, `INSERT INTO transport_delivery_checkpoints
        (module_name,tenant_id,consumer_group,queue_family,event_id,envelope_digest,payload_digest,attempt,status,error_digest,updated_at)
        VALUES ('base','01890f8e-7b6d-7cc0-88c4-dc0c0c07398f','group','family','`+eventID+`',repeat('a',64),repeat('b',64),1,'FAILED',repeat('c',64),now())`)
}

func assertBaseRecoveryDownRejected(t *testing.T, pg *dbtest.PostgresDB, down, table, message string) {
	t.Helper()
	err := pg.DB.Exec(down).Error
	if err == nil {
		t.Fatalf("recovery down accepted populated %s", table)
	}
	assertRecoveryGuardError(t, err, message)
	for _, existingTable := range moduleops.CanonicalSchemaTables {
		if !pg.DB.Migrator().HasTable(existingTable) {
			t.Fatalf("failed recovery down dropped canonical table %s before rejecting %s", existingTable, table)
		}
	}
	var rows int64
	if err := pg.DB.Table(table).Count(&rows).Error; err != nil || rows != 1 {
		t.Fatalf("populated %s was not preserved atomically: rows=%d err=%v", table, rows, err)
	}
}

func assertBaseRecoveryTables(t *testing.T, pg *dbtest.PostgresDB, want bool) {
	t.Helper()
	for _, table := range []string{"transport_delivery_attempts", "transport_delivery_checkpoints"} {
		if got := pg.DB.Migrator().HasTable(table); got != want {
			t.Fatalf("table %s presence=%v want=%v", table, got, want)
		}
	}
}

func assertBaseRecoverySchemaBoundaries(t *testing.T, pg *dbtest.PostgresDB) {
	t.Helper()
	var routines, triggers int64
	if err := pg.DB.Raw(`SELECT count(*) FROM pg_proc p JOIN pg_namespace n ON n.oid=p.pronamespace LEFT JOIN pg_depend d ON d.classid='pg_proc'::regclass AND d.objid=p.oid AND d.deptype='e' WHERE n.nspname=current_schema() AND d.objid IS NULL`).Scan(&routines).Error; err != nil {
		t.Fatal(err)
	}
	if err := pg.DB.Raw(`SELECT count(*) FROM pg_trigger WHERE NOT tgisinternal`).Scan(&triggers).Error; err != nil {
		t.Fatal(err)
	}
	if routines != 0 || triggers != 0 {
		t.Fatalf("authored routines=%d triggers=%d", routines, triggers)
	}
}

func assertRecoveryGuardError(t *testing.T, err error, message string) {
	t.Helper()
	var state interface{ SQLState() string }
	if !errors.As(err, &state) || state.SQLState() != "55000" {
		t.Fatalf("recovery guard SQLSTATE=%v err=%v", state, err)
	}
	if !strings.Contains(err.Error(), message) {
		t.Fatalf("recovery guard error=%q missing %q", err, message)
	}
}
