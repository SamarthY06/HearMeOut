# Database Schema (Postgres 16) - exact DDL

Privacy-first: no raw phone numbers, names, or photos. Messages are NOT stored here (ephemeral in Redis). This is the canonical schema; migrations live in `db/migrations` (golang-migrate, forward-only).

## Extensions & enums
```sql
CREATE EXTENSION IF NOT EXISTS "pgcrypto";   -- gen_random_uuid()

CREATE TYPE user_role           AS ENUM ('seeker', 'listener');
CREATE TYPE account_status      AS ENUM ('active', 'suspended', 'deleted');
CREATE TYPE verification_status AS ENUM ('pending', 'verified', 'rejected');
CREATE TYPE session_mode        AS ENUM ('chat', 'call');
CREATE TYPE session_status      AS ENUM ('requested','ringing','active','ended','cancelled','dropped');
```

## accounts (login identity, no PII in clear)
```sql
CREATE TABLE accounts (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    phone_hash   BYTEA NOT NULL,                 -- HMAC-SHA256(phone, server_secret)
    role         user_role NOT NULL,
    status       account_status NOT NULL DEFAULT 'active',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_accounts_phone_hash ON accounts (phone_hash);
```

## profiles (anonymous display identity)
```sql
CREATE TABLE profiles (
    account_id  UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    alias       TEXT NOT NULL,                   -- e.g. "Quiet Fox 42"
    languages   TEXT[] NOT NULL DEFAULT '{}',    -- ['hi','en']
    topics      TEXT[] NOT NULL DEFAULT '{}',    -- ['stress','breakup']
    city        TEXT,                            -- coarse only (e.g. 'gurgaon')
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

## listeners (verified guide details)
```sql
CREATE TABLE listeners (
    account_id          UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    bio                 TEXT,
    verification_status verification_status NOT NULL DEFAULT 'pending',
    rating              NUMERIC(3,2) NOT NULL DEFAULT 0.0,   -- 0.00..5.00
    total_sessions      INTEGER NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- only verified listeners are queried for matching -> partial index
CREATE INDEX idx_listeners_verified ON listeners (account_id)
    WHERE verification_status = 'verified';
```

## sessions (interaction metadata; partition by month)
```sql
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

-- example monthly partition (created ahead by a cron/job)
CREATE TABLE sessions_2026_06 PARTITION OF sessions
    FOR VALUES FROM ('2026-06-01') TO ('2026-07-01');

CREATE INDEX idx_sessions_listener ON sessions (listener_id, started_at DESC);
CREATE INDEX idx_sessions_seeker   ON sessions (seeker_id, started_at DESC);
```

## reports (safety/abuse)
```sql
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
```

## blocks (exclude from future matching)
```sql
CREATE TABLE blocks (
    blocker_id  UUID NOT NULL REFERENCES accounts(id),
    blocked_id  UUID NOT NULL REFERENCES accounts(id),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (blocker_id, blocked_id)
);
```

## verifications (sensitive - access-controlled docs in R2)
```sql
CREATE TABLE verifications (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id  UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    doc_type    TEXT NOT NULL,        -- 'aadhaar' | 'other'
    doc_ref     TEXT NOT NULL,        -- R2 object key (never returned to clients)
    reviewer_id UUID,
    decision    verification_status,
    decided_at  TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_verifications_account ON verifications (account_id);
```

## device_tokens (push targets)
```sql
CREATE TABLE device_tokens (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id   UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    platform     TEXT NOT NULL,       -- 'ios' | 'android'
    fcm_token    TEXT,                -- Android (or iOS via FCM)
    voip_token   TEXT,                -- iOS PushKit VoIP token
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_device_tokens_account ON device_tokens (account_id);
```

## Notes
- `phone_hash` uses HMAC (keyed) not plain hash, so a leaked DB cannot be brute-forced against a phone-number dictionary without the server secret.
- Serializers must never select `phone_hash`, `verifications.doc_ref`, or `device_tokens.*` into any client response.
- `duration_sec` filled on transition to `ended`/`dropped`.
- Retention job: purge old partitions per retention policy (DPDP minimization).
