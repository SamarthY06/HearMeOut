-- Encrypt conversation content at rest. Chat bodies and transcript text are now
-- sealed in the API layer (XChaCha20-Poly1305) and only ciphertext is stored,
-- so a DB dump or injection leaks nothing readable. Admins read decrypted
-- content through the audited API path, never via raw SQL.
--
-- Plaintext columns are kept NULLABLE for backward compatibility (legacy rows /
-- encryption-disabled dev), but new writes populate the *_cipher columns.

ALTER TABLE messages
    ADD COLUMN body_cipher BYTEA,
    ADD COLUMN body_nonce  BYTEA,
    ADD COLUMN key_id       TEXT;
ALTER TABLE messages ALTER COLUMN body DROP NOT NULL;

ALTER TABLE transcript_segments
    ADD COLUMN text_cipher BYTEA,
    ADD COLUMN text_nonce  BYTEA,
    ADD COLUMN key_id       TEXT;
ALTER TABLE transcript_segments ALTER COLUMN text DROP NOT NULL;

-- The operator-visible flags table must not hold raw user text. Make snippet
-- optional so the safety pipeline can store category-only flags.
ALTER TABLE moderation_flags ALTER COLUMN snippet DROP NOT NULL;

-- Operator-readable safety decisions (the verdict timeline shown in admin).
-- No raw conversation text lives here - only categories, severity, action.
CREATE TABLE safety_verdicts (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id  UUID NOT NULL,
    message_id  UUID,
    source      TEXT NOT NULL DEFAULT 'chat',  -- chat | transcript
    categories  TEXT[] NOT NULL DEFAULT '{}',
    severity    INTEGER NOT NULL DEFAULT 0,     -- 1 low .. 3 high
    action      TEXT NOT NULL,                  -- allow|redact|warn|terminate|crisis
    model       TEXT NOT NULL DEFAULT '',
    rationale   TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_verdicts_session ON safety_verdicts (session_id, created_at DESC);
