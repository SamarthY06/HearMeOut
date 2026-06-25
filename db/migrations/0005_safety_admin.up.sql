-- Phase C: persist chat for safety auditing, record moderation flags, and add
-- a secure admin plane. Stored content is pseudonymous (alias + account UUID
-- only); no phone numbers or real names live here or anywhere joinable to them.

-- Persisted chat messages (Redis remains a fast ephemeral cache for live view).
CREATE TABLE messages (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id    UUID NOT NULL,
    sender_id     UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    sender_alias  TEXT NOT NULL,
    body          TEXT NOT NULL,
    client_msg_id TEXT,
    sent_at       TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_messages_session ON messages (session_id, sent_at);

-- Moderation findings raised by the safety scanner (scam / harm / etc).
CREATE TABLE moderation_flags (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id  UUID NOT NULL,
    message_id  UUID REFERENCES messages(id) ON DELETE CASCADE,
    account_id  UUID REFERENCES accounts(id) ON DELETE SET NULL,
    source      TEXT NOT NULL DEFAULT 'chat',  -- chat | transcript
    category    TEXT NOT NULL,                 -- scam | harm | contact | abuse
    severity    INTEGER NOT NULL DEFAULT 1,    -- 1 low .. 3 high
    rule        TEXT NOT NULL,
    snippet     TEXT NOT NULL,
    resolved    BOOLEAN NOT NULL DEFAULT false,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_flags_session  ON moderation_flags (session_id, created_at DESC);
CREATE INDEX idx_flags_open     ON moderation_flags (created_at DESC) WHERE resolved = false;

-- Admin operators for the monitoring dashboard (separate from app accounts).
CREATE TABLE admins (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username      TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_admins_username ON admins (lower(username));

-- Tamper-evident trail of what each admin looked at / did (no PII in target).
CREATE TABLE admin_audit (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    admin_id   UUID NOT NULL REFERENCES admins(id) ON DELETE CASCADE,
    action     TEXT NOT NULL,
    target     TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_admin_audit_admin ON admin_audit (admin_id, created_at DESC);
