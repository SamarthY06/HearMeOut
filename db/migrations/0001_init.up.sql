-- Hear Me Out initial schema. Privacy-first: no raw phone/name/photo.
CREATE EXTENSION IF NOT EXISTS "pgcrypto";

CREATE TYPE user_role           AS ENUM ('seeker', 'listener');
CREATE TYPE account_status      AS ENUM ('active', 'suspended', 'deleted');
CREATE TYPE verification_status AS ENUM ('pending', 'verified', 'rejected');
CREATE TYPE session_mode        AS ENUM ('chat', 'call');
CREATE TYPE session_status      AS ENUM ('requested','ringing','active','ended','cancelled','dropped');

CREATE TABLE accounts (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    phone_hash BYTEA NOT NULL,
    role       user_role NOT NULL,
    status     account_status NOT NULL DEFAULT 'active',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_accounts_phone_hash ON accounts (phone_hash);

CREATE TABLE profiles (
    account_id UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    alias      TEXT NOT NULL,
    languages  TEXT[] NOT NULL DEFAULT '{}',
    topics     TEXT[] NOT NULL DEFAULT '{}',
    city       TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE listeners (
    account_id          UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    bio                 TEXT,
    verification_status verification_status NOT NULL DEFAULT 'pending',
    rating              NUMERIC(3,2) NOT NULL DEFAULT 0.0,
    total_sessions      INTEGER NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_listeners_verified ON listeners (account_id)
    WHERE verification_status = 'verified';

CREATE TABLE sessions (
    id           UUID NOT NULL DEFAULT gen_random_uuid(),
    seeker_id    UUID NOT NULL REFERENCES accounts(id),
    listener_id  UUID NOT NULL REFERENCES accounts(id),
    mode         session_mode NOT NULL,
    status       session_status NOT NULL DEFAULT 'requested',
    started_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    ended_at     TIMESTAMPTZ,
    duration_sec INTEGER,
    PRIMARY KEY (id, started_at)
) PARTITION BY RANGE (started_at);

CREATE TABLE sessions_default PARTITION OF sessions DEFAULT;
CREATE INDEX idx_sessions_listener ON sessions (listener_id, started_at DESC);
CREATE INDEX idx_sessions_seeker   ON sessions (seeker_id, started_at DESC);

CREATE TABLE reports (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    session_id  UUID NOT NULL,
    reporter_id UUID NOT NULL REFERENCES accounts(id),
    reason      TEXT NOT NULL,
    details     TEXT,
    resolution  TEXT,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_reports_session ON reports (session_id);

CREATE TABLE blocks (
    blocker_id UUID NOT NULL REFERENCES accounts(id),
    blocked_id UUID NOT NULL REFERENCES accounts(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (blocker_id, blocked_id)
);

CREATE TABLE verifications (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id  UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    doc_type    TEXT NOT NULL,
    doc_ref     TEXT NOT NULL,
    reviewer_id UUID,
    decision    verification_status,
    decided_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_verifications_account ON verifications (account_id);

CREATE TABLE device_tokens (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    platform   TEXT NOT NULL,
    fcm_token  TEXT,
    voip_token TEXT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_device_tokens_account ON device_tokens (account_id);
