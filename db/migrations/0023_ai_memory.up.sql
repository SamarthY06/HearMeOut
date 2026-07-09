-- AI companion: cross-session memory + persona choice.
-- The agent summarises each conversation on end; summaries are stored per
-- account and injected into the next session's prompt so the companion can
-- remember and reference past talks. ai_persona persists the user's chosen
-- companion (ava | arjun) across sessions. Memory is server-only, never shown
-- to other users (same privacy posture as email/name).

ALTER TABLE accounts ADD COLUMN ai_persona TEXT;

CREATE TABLE ai_memories (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    session_id UUID,
    summary    TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Fetch a user's recent memories fast (most-recent-first).
CREATE INDEX idx_ai_memories_account ON ai_memories (account_id, created_at DESC);
