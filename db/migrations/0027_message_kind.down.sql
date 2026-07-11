DROP INDEX IF EXISTS idx_messages_call_event;
ALTER TABLE messages
    DROP COLUMN IF EXISTS duration_sec,
    DROP COLUMN IF EXISTS event,
    DROP COLUMN IF EXISTS kind;
