-- Withdrawals: listeners choose how their wallet balance reaches their bank.
--   'weekly'  = auto-batched payout (fewest payout fees → we pass that on as FREE).
--   'instant' = on-demand "Withdraw now" (may carry a small payout fee).
-- The actual bank transfer (RazorpayX) is Phase B; this records the request +
-- moves money out of the spendable wallet into a pending payout.

ALTER TABLE listener_payout_methods
  ADD COLUMN cadence TEXT NOT NULL DEFAULT 'weekly'; -- 'weekly' | 'instant'

-- Snapshot the destination + how it was triggered on each payout record.
ALTER TABLE listener_payouts ADD COLUMN upi_id TEXT;
ALTER TABLE listener_payouts ADD COLUMN kind TEXT NOT NULL DEFAULT 'instant'; -- 'instant' | 'weekly'
ALTER TABLE listener_payouts ADD COLUMN processed_at TIMESTAMPTZ;
ALTER TABLE listener_payouts ADD COLUMN failure_reason TEXT;

CREATE INDEX idx_payouts_pending ON listener_payouts (status, created_at) WHERE status = 'pending';
