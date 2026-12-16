DO $$
DECLARE
    evidence_exists boolean := false;
BEGIN
    IF to_regclass('event_dead_letters') IS NOT NULL THEN
        EXECUTE 'SELECT EXISTS (SELECT 1 FROM event_dead_letters WHERE replay_command_digest <> ''0000000000000000000000000000000000000000000000000000000000000000'')'
            INTO evidence_exists;
    END IF;
    IF evidence_exists THEN
        RAISE EXCEPTION 'moduleops replay receipt rollback blocked: event_dead_letters contains accepted replay evidence'
            USING ERRCODE = '55000';
    END IF;
END
$$;
ALTER TABLE IF EXISTS event_dead_letters
    DROP CONSTRAINT IF EXISTS chk_event_dead_letters_replay_command_digest_sha256;
ALTER TABLE IF EXISTS event_dead_letters
    DROP COLUMN IF EXISTS replay_command_digest;
