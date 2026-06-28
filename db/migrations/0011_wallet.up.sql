-- Wallets & payments. Server-authoritative balance (paise) + an immutable,
-- append-only ledger. The no-negative-balance invariant is enforced both here
-- (CHECK) and in code (row-locked debits).

CREATE TABLE wallets (
    account_id    UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    balance_paise BIGINT NOT NULL DEFAULT 0 CHECK (balance_paise >= 0),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TYPE ledger_kind AS ENUM (
    'topup', 'escrow_hold', 'escrow_release', 'settle_in', 'settle_out', 'payout', 'adjust'
);

-- Immutable ledger: one row per balance movement. amount_paise is signed
-- (+ credit, - debit). idempotency_key dedupes retries/replays.
CREATE TABLE wallet_ledger (
    id              BIGSERIAL PRIMARY KEY,
    account_id      UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    kind            ledger_kind NOT NULL,
    amount_paise    BIGINT NOT NULL,
    balance_after   BIGINT NOT NULL,
    ref_type        TEXT,
    ref_id          TEXT,
    idempotency_key TEXT UNIQUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_wallet_ledger_account ON wallet_ledger (account_id, created_at DESC);

-- Top-up intents (Razorpay order -> webhook-confirmed payment).
CREATE TABLE payment_intents (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    account_id          UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    amount_paise        BIGINT NOT NULL,
    status              TEXT NOT NULL DEFAULT 'created',   -- created|paid|failed
    razorpay_order_id   TEXT,
    razorpay_payment_id TEXT,
    idempotency_key     TEXT UNIQUE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Escrow: a seeker's fee held until a real connection settles it to the listener
-- (resolved / 30-min / seeker-ended-after-min) or releases it back (listener ghost).
CREATE TABLE escrows (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    ref_type     TEXT NOT NULL,                 -- 'request' | 'session'
    ref_id       TEXT NOT NULL,
    seeker_id    UUID NOT NULL REFERENCES accounts(id),
    listener_id  UUID REFERENCES accounts(id),
    amount_paise BIGINT NOT NULL,
    state        TEXT NOT NULL DEFAULT 'held',   -- held|settled|released
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX idx_escrows_ref ON escrows (ref_type, ref_id);

-- Listener earnings payouts (RazorpayX/Route), batched.
CREATE TABLE listener_payouts (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    listener_id        UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    amount_paise       BIGINT NOT NULL,
    status             TEXT NOT NULL DEFAULT 'pending',  -- pending|processing|paid|failed
    razorpay_payout_id TEXT,
    period             TEXT,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
