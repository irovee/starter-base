ALTER TABLE module_purge_steps
    ADD COLUMN IF NOT EXISTS eligibility_policy text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS eligibility_evidence_json jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(eligibility_evidence_json) = 'array'),
    ADD COLUMN IF NOT EXISTS eligibility_decision_digest text NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS eligibility_blocked_reason text NOT NULL DEFAULT '';
