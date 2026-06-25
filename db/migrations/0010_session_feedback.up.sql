-- Post-session feedback: one row per (session, rater). Feeds the listener's
-- aggregate rating and the affinity/reconnection signal. sentiment is +1
-- (helped) or -1 (didn't help).
CREATE TABLE session_feedback (
    session_id      UUID NOT NULL,
    rater_id        UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    ratee_id        UUID NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    sentiment       SMALLINT NOT NULL,
    would_reconnect BOOLEAN NOT NULL DEFAULT false,
    tags            TEXT[] NOT NULL DEFAULT '{}',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (session_id, rater_id)
);

CREATE INDEX idx_session_feedback_ratee ON session_feedback (ratee_id);
