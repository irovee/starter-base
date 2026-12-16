-- base:allow-missing-policy-index -- Operational queue evidence uses family/tenant workload indexes.

ALTER TABLE event_inbox ADD COLUMN IF NOT EXISTS envelope_digest char(64);
ALTER TABLE event_inbox ADD COLUMN IF NOT EXISTS payload_digest char(64);

-- Existing envelopes were not retained by the legacy inbox. A deterministic
-- impossible digest preserves the row while forcing any replay to fail closed;
-- reconstructing a payload digest from incomplete history is prohibited.
UPDATE event_inbox
SET envelope_digest = '0000000000000000000000000000000000000000000000000000000000000000'
WHERE envelope_digest IS NULL;
UPDATE event_inbox
SET payload_digest = '0000000000000000000000000000000000000000000000000000000000000000'
WHERE payload_digest IS NULL;

ALTER TABLE event_inbox ALTER COLUMN envelope_digest SET NOT NULL;
ALTER TABLE event_inbox ALTER COLUMN payload_digest SET NOT NULL;
ALTER TABLE event_inbox ADD CONSTRAINT chk_event_inbox_envelope_digest_sha256 CHECK (envelope_digest ~ '^[0-9a-f]{64}$');
ALTER TABLE event_inbox ADD CONSTRAINT chk_event_inbox_payload_digest_sha256 CHECK (payload_digest ~ '^[0-9a-f]{64}$');

CREATE TABLE IF NOT EXISTS event_dead_letters (
    id text PRIMARY KEY,
    module_name text NOT NULL,
    consumer_group text NOT NULL,
    queue_family text NOT NULL,
    tenant_id uuid NOT NULL,
    envelope_json jsonb NOT NULL CHECK (jsonb_typeof(envelope_json) = 'object'),
    envelope_digest char(64) NOT NULL CHECK (envelope_digest ~ '^[0-9a-f]{64}$'),
    payload_digest char(64) NOT NULL CHECK (payload_digest ~ '^[0-9a-f]{64}$'),
    attempts integer NOT NULL CHECK (attempts > 0),
    error_digest char(64) NOT NULL CHECK (error_digest ~ '^[0-9a-f]{64}$'),
    failed_at timestamptz NOT NULL,
    reconciliation_event_id text NOT NULL,
    replay_command_id text NOT NULL DEFAULT '',
    replay_command_digest char(64) NOT NULL DEFAULT '0000000000000000000000000000000000000000000000000000000000000000',
    replay_actor_id text NOT NULL DEFAULT '',
    replay_reason text NOT NULL DEFAULT '',
    replay_correlation_id text NOT NULL DEFAULT '',
    replayed_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (module_name, consumer_group, queue_family, reconciliation_event_id)
);
CREATE INDEX IF NOT EXISTS idx_event_dead_letters_tenant ON event_dead_letters (tenant_id, failed_at, id);
CREATE INDEX IF NOT EXISTS idx_event_dead_letters_family ON event_dead_letters (module_name, consumer_group, queue_family, failed_at);
