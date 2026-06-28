-- Outcome instrumentation ("the moat"): capture per-session signals richly from
-- day one. This compounding data improves matching over time (affinity, helped
-- rate, reliability) and can't be copied by a competitor.

CREATE TABLE outcomes (
    session_id      UUID PRIMARY KEY,   -- one outcome per session
    seeker_id       UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    listener_id     UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    helped          BOOLEAN,            -- seeker felt helped (from feedback)
    would_reconnect BOOLEAN,            -- seeker would talk to this listener again
    resolved        BOOLEAN,            -- seeker marked it resolved
    engaged         BOOLEAN NOT NULL DEFAULT false, -- listener actually showed up
    duration_sec    INTEGER,
    mode            TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_outcomes_listener ON outcomes (listener_id, created_at DESC);
-- Affinity lookup: which listeners a given seeker would reconnect with.
CREATE INDEX idx_outcomes_affinity ON outcomes (seeker_id, listener_id)
    WHERE would_reconnect = true;

-- Reliability counters on the listener: acceptance rate = accepted / offered.
ALTER TABLE listeners ADD COLUMN offered_count  INTEGER NOT NULL DEFAULT 0;
ALTER TABLE listeners ADD COLUMN accepted_count INTEGER NOT NULL DEFAULT 0;
