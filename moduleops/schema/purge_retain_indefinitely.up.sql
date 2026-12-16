ALTER TABLE module_purge_steps
    DROP CONSTRAINT IF EXISTS module_purge_steps_disposition_check,
    DROP CONSTRAINT IF EXISTS chk_module_purge_steps_disposition;

ALTER TABLE module_purge_steps
    ADD CONSTRAINT chk_module_purge_steps_disposition
    CHECK (disposition IN ('delete', 'anonymize', 'retain_with_evidence', 'retain_indefinitely'));
