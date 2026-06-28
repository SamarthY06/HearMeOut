-- Waitlist + admission. Gating is dual-mode: only the SEEK action is gated;
-- listening is never gated (becoming a listener is the skip-the-line path).
-- Admission state lives here (not on accounts.status) so the feature is fully
-- isolated and flag-gated.

CREATE TABLE waitlist (
    account_id  UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    joined_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    source      TEXT NOT NULL DEFAULT 'organic',   -- organic | referral
    admitted_at TIMESTAMPTZ
);
-- Fast scan of the pending queue in join order.
CREATE INDEX idx_waitlist_pending ON waitlist (joined_at) WHERE admitted_at IS NULL;

-- Singleton admission policy (one row, id=true).
CREATE TABLE admission_settings (
    id                 BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    max_active_seekers INTEGER NOT NULL DEFAULT 25,
    batch_size         INTEGER NOT NULL DEFAULT 10,
    auto_admit         BOOLEAN NOT NULL DEFAULT true
);
INSERT INTO admission_settings (id) VALUES (true) ON CONFLICT DO NOTHING;
