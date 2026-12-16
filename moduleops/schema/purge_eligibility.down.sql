ALTER TABLE IF EXISTS module_purge_steps
    DROP COLUMN IF EXISTS eligibility_blocked_reason,
    DROP COLUMN IF EXISTS eligibility_decision_digest,
    DROP COLUMN IF EXISTS eligibility_evidence_json,
    DROP COLUMN IF EXISTS eligibility_policy;
