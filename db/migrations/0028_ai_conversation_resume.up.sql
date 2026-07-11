-- "Pause on zero balance -> top up -> resume the SAME AI conversation."
-- A stable conversation identity outlives a single room/session: when a session
-- is paused (the wallet hit zero) the client can top up and START a new session
-- that REUSES this conversation_id, carrying over the persona, memory and the
-- saved recent transcript so the resumed room feels continuous.

-- 1. Stable conversation identity on (AI) sessions. Each new session defaults to
--    its own fresh conversation; a resume passes an existing conversation_id
--    explicitly so the new room joins the same conversation. Existing rows are
--    backfilled with a fresh uuid each by the DEFAULT.
ALTER TABLE sessions
    ADD COLUMN conversation_id UUID NOT NULL DEFAULT gen_random_uuid(),
    -- Distinguishes a session ended by zero-balance ('paused_zero_balance', a
    -- resumable pause) from a normal user-ended session (left NULL).
    ADD COLUMN ended_reason    TEXT;

-- Resume + ownership lookups by conversation.
CREATE INDEX idx_sessions_conversation ON sessions (conversation_id);

-- 2. Recent transcript per conversation, so a paused conversation's last turns
--    survive the room being torn down and can be replayed into the resumed room.
--    turns = an ordered JSON array of {"role":"user"|"assistant","text":"..."},
--    trimmed to the last ~40 turns in code. Keyed by conversation_id (many
--    sessions can share one conversation), one row per conversation.
CREATE TABLE ai_conversation_transcripts (
    conversation_id UUID PRIMARY KEY,
    turns           JSONB       NOT NULL DEFAULT '[]'::jsonb,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
