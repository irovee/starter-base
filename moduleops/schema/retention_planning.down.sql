DO $$
DECLARE
    governed_rows_exist boolean := false;
    governed_table text;
BEGIN
    FOREACH governed_table IN ARRAY ARRAY[
        'retention_rule_manifests',
        'retention_event_contract_rules',
        'retention_legal_holds',
        'retention_dry_run_receipts'
    ]
    LOOP
        IF to_regclass(governed_table) IS NOT NULL THEN
            EXECUTE format('SELECT EXISTS (SELECT 1 FROM %I LIMIT 1)', governed_table)
                INTO governed_rows_exist;
            IF governed_rows_exist THEN
                RAISE EXCEPTION 'cannot remove retention planning schema while governed metadata or evidence exists';
            END IF;
        END IF;
    END LOOP;
END
$$;
DROP TABLE IF EXISTS retention_dry_run_receipts;
DROP TABLE IF EXISTS retention_legal_holds;
DROP TABLE IF EXISTS retention_event_contract_rules;
DROP TABLE IF EXISTS retention_rule_manifests;
DROP INDEX IF EXISTS idx_event_inbox_tenant_contract_cursor;
DROP INDEX IF EXISTS idx_event_outbox_tenant_contract_cursor;
