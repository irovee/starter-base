ALTER TABLE event_dead_letters
    ADD COLUMN IF NOT EXISTS replay_command_digest char(64);
-- base:not-null-backfill -- Legacy replay rows cannot prove an exact command and remain conflict-only.
UPDATE event_dead_letters
SET replay_command_digest = '0000000000000000000000000000000000000000000000000000000000000000'
WHERE replay_command_digest IS NULL;
ALTER TABLE event_dead_letters
    ALTER COLUMN replay_command_digest SET DEFAULT '0000000000000000000000000000000000000000000000000000000000000000',
    ALTER COLUMN replay_command_digest SET NOT NULL;
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_constraint
        WHERE conrelid = 'event_dead_letters'::regclass
          AND conname = 'chk_event_dead_letters_replay_command_digest_sha256'
    ) THEN
        ALTER TABLE event_dead_letters
            ADD CONSTRAINT chk_event_dead_letters_replay_command_digest_sha256
            CHECK (replay_command_digest ~ '^[0-9a-f]{64}$');
    END IF;
END
$$;
