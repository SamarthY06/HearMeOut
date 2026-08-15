DROP INDEX IF EXISTS idx_payouts_razorpay_id;
ALTER TABLE listener_payout_methods DROP COLUMN IF EXISTS razorpay_fund_account_id;
ALTER TABLE listener_payout_methods DROP COLUMN IF EXISTS razorpay_contact_id;
ALTER TABLE listener_payouts DROP COLUMN IF EXISTS attempts;
