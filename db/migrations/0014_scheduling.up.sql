-- Scheduling (fallback for when a listener is free later, not now). A seeker and
-- listener agree a time; at that time the seeker is prompted to reconnect via the
-- normal pinned-listener flow (reusing matching + escrow). No new money logic.

CREATE TABLE scheduled_sessions (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    seeker_id     UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    listener_id   UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    proposed_by   UUID NOT NULL REFERENCES accounts(id),
    scheduled_at  TIMESTAMPTZ NOT NULL,
    mode          session_mode NOT NULL,
    -- proposed -> accepted -> (due) -> fulfilled | no_show ; or cancelled.
    status        TEXT NOT NULL DEFAULT 'proposed',
    reminded_at   TIMESTAMPTZ,   -- when the pre-session reminder was sent
    fired_at      TIMESTAMPTZ,   -- when the connect prompt was published at due time
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Worker scans accepted schedules by time.
CREATE INDEX idx_scheduled_due ON scheduled_sessions (scheduled_at)
    WHERE status = 'accepted';
-- A user's upcoming schedule list.
CREATE INDEX idx_scheduled_seeker ON scheduled_sessions (seeker_id, scheduled_at DESC);
CREATE INDEX idx_scheduled_listener ON scheduled_sessions (listener_id, scheduled_at DESC);
