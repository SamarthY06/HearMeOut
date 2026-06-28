-- Where a listener gets paid. They must add a UPI ID (or bank) before earnings
-- can be withdrawn (RazorpayX payout integration is Phase B; this collects the
-- destination). One method per listener.
CREATE TABLE listener_payout_methods (
    account_id   UUID PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    method       TEXT NOT NULL DEFAULT 'upi',   -- 'upi' | 'bank'
    upi_id       TEXT,                            -- e.g. name@bank (UPI VPA)
    bank_account TEXT,                            -- encrypted at rest in prod
    bank_ifsc    TEXT,
    bank_name    TEXT,
    verified     BOOLEAN NOT NULL DEFAULT false,  -- set after a ₹1 verify payout (Phase B)
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);
