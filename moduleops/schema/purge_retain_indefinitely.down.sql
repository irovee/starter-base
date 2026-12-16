DO $$
BEGIN
    IF EXISTS (
        SELECT 1
        FROM module_purge_steps
        WHERE disposition = 'retain_indefinitely'
    ) THEN
        RAISE EXCEPTION 'cannot remove retain_indefinitely while module_purge_steps contains retained evidence';
    END IF;
END
$$;

ALTER TABLE module_purge_steps
    DROP CONSTRAINT IF EXISTS module_purge_steps_disposition_check,
    DROP CONSTRAINT IF EXISTS chk_module_purge_steps_disposition;

ALTER TABLE module_purge_steps
    ADD CONSTRAINT chk_module_purge_steps_disposition
    CHECK (disposition IN ('delete', 'anonymize', 'retain_with_evidence'));
