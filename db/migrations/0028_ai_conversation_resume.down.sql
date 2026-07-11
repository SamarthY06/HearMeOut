DROP TABLE IF EXISTS ai_conversation_transcripts;
DROP INDEX IF EXISTS idx_sessions_conversation;
ALTER TABLE sessions
    DROP COLUMN IF EXISTS ended_reason,
    DROP COLUMN IF EXISTS conversation_id;
