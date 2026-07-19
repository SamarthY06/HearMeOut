-- listener_seen_at records when the LISTENER actually opened a session (fetched
-- it after accepting), i.e. proof of presence. It is DELIBERATELY separate from
-- engaged_at: engaged_at is the money gate (a listener is only paid for a call
-- once they truly participate), while listener_seen_at only means "they showed
-- up to the thread". The ghost sweeper uses this to stop tearing down a chat out
-- from under a present listener who is still composing their first reply, without
-- ever loosening the payment rule.
ALTER TABLE sessions ADD COLUMN IF NOT EXISTS listener_seen_at timestamptz;
