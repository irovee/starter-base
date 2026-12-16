DROP TABLE IF EXISTS event_dead_letters;
ALTER TABLE IF EXISTS event_inbox DROP CONSTRAINT IF EXISTS chk_event_inbox_payload_digest_sha256;
ALTER TABLE IF EXISTS event_inbox DROP CONSTRAINT IF EXISTS chk_event_inbox_envelope_digest_sha256;
ALTER TABLE IF EXISTS event_inbox DROP COLUMN IF EXISTS payload_digest;
ALTER TABLE IF EXISTS event_inbox DROP COLUMN IF EXISTS envelope_digest;
