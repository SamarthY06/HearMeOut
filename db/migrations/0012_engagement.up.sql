-- Engagement + reliability. A session is "engaged" once the LISTENER actually
-- shows up (sends a message, or the call connects). Settlement is gated on this:
-- engaged -> the listener earns; accepted-then-ghosted -> the fee is released to
-- the seeker and the listener takes a ghost mark.

ALTER TABLE sessions ADD COLUMN engaged_at TIMESTAMPTZ;

ALTER TABLE listeners ADD COLUMN ghost_count INTEGER NOT NULL DEFAULT 0;
