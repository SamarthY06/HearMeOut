DROP INDEX IF EXISTS idx_payouts_pending;
ALTER TABLE listener_payouts DROP COLUMN IF EXISTS failure_reason;
ALTER TABLE listener_payouts DROP COLUMN IF EXISTS processed_at;
ALTER TABLE listener_payouts DROP COLUMN IF EXISTS kind;
ALTER TABLE listener_payouts DROP COLUMN IF EXISTS upi_id;
ALTER TABLE listener_payout_methods DROP COLUMN IF EXISTS cadence;
