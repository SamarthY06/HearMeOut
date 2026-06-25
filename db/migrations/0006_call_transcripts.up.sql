-- Analysis plane: persist call transcripts (speech-to-text segments) for the
-- same safety auditing the chat path already gets. Pseudonymous only (speaker
-- account UUID + alias/role); raw audio is never stored.

CREATE TABLE transcript_segments (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id    UUID NOT NULL,
    speaker_id    UUID REFERENCES accounts(id) ON DELETE SET NULL,
    speaker_alias TEXT NOT NULL DEFAULT '',
    speaker_role  TEXT NOT NULL DEFAULT 'unknown', -- seeker | listener | unknown
    text          TEXT NOT NULL,
    lang          TEXT,
    start_ms      INTEGER,  -- offset from call start (best effort)
    end_ms        INTEGER,
    is_final      BOOLEAN NOT NULL DEFAULT true,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_transcripts_session ON transcript_segments (session_id, start_ms);

-- Let a moderation flag reference a transcript segment (mirrors message_id for
-- chat). Transcript flags carry source = 'transcript' and a NULL message_id.
ALTER TABLE moderation_flags
    ADD COLUMN transcript_segment_id UUID REFERENCES transcript_segments(id) ON DELETE CASCADE;
