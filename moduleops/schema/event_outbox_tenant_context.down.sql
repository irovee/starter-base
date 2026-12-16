DO $$
DECLARE
    tenantless_rows_exist boolean := false;
BEGIN
    IF to_regclass('event_outbox') IS NOT NULL THEN
        EXECUTE 'SELECT EXISTS (SELECT 1 FROM event_outbox WHERE tenant_id IS NULL LIMIT 1)'
            INTO tenantless_rows_exist;
    END IF;
    IF tenantless_rows_exist THEN
        RAISE EXCEPTION 'cannot require event_outbox tenant scope while tenantless events exist'
            USING ERRCODE = '55000';
    END IF;
END
$$;

ALTER TABLE IF EXISTS event_outbox
    ALTER COLUMN tenant_id SET NOT NULL;
