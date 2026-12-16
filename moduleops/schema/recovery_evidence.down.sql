-- Delivery recovery rows are certification evidence. This preflight is
-- composed before every canonical schema drop and allows rollback only while
-- both additive evidence tables are empty or absent.
DO $$
DECLARE
    evidence_exists boolean := false;
BEGIN
    IF to_regclass('transport_delivery_attempts') IS NOT NULL THEN
        EXECUTE 'SELECT EXISTS (SELECT 1 FROM transport_delivery_attempts LIMIT 1)' INTO evidence_exists;
        IF evidence_exists THEN
            RAISE EXCEPTION 'moduleops recovery rollback blocked: transport_delivery_attempts contains evidence'
                USING ERRCODE = '55000';
        END IF;
    END IF;
    IF to_regclass('transport_delivery_checkpoints') IS NOT NULL THEN
        EXECUTE 'SELECT EXISTS (SELECT 1 FROM transport_delivery_checkpoints LIMIT 1)' INTO evidence_exists;
        IF evidence_exists THEN
            RAISE EXCEPTION 'moduleops recovery rollback blocked: transport_delivery_checkpoints contains evidence'
                USING ERRCODE = '55000';
        END IF;
    END IF;
END
$$;
DROP TABLE IF EXISTS transport_delivery_checkpoints;
DROP TABLE IF EXISTS transport_delivery_attempts;
