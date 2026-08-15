-- Payout fulfilment (RazorpayX money-out, Phase B).
-- The worker turns a pending listener_payouts row into a real UPI transfer and
-- reconciles the async result from the RazorpayX payout webhook.

-- Retry accounting: each fulfilment attempt bumps this; after the cap the payout
-- is marked failed and the debited earnings are refunded to the wallet.
ALTER TABLE listener_payouts ADD COLUMN IF NOT EXISTS attempts INTEGER NOT NULL DEFAULT 0;

-- Cache the RazorpayX contact + fund account per listener so we create them once,
-- not on every payout. Cleared by SetUPI when the destination UPI changes.
ALTER TABLE listener_payout_methods ADD COLUMN IF NOT EXISTS razorpay_contact_id TEXT;
ALTER TABLE listener_payout_methods ADD COLUMN IF NOT EXISTS razorpay_fund_account_id TEXT;

-- Reconcile a payout webhook back to its row in O(1).
CREATE INDEX IF NOT EXISTS idx_payouts_razorpay_id
  ON listener_payouts (razorpay_payout_id) WHERE razorpay_payout_id IS NOT NULL;
