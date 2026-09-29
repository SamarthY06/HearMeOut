-- Affinity lookup by recency: AffinityListeners returns a seeker's 50 most
-- recently reconnect-rated distinct listeners, so index (seeker_id, created_at)
-- over only the would-reconnect rows.
CREATE INDEX IF NOT EXISTS idx_outcomes_affinity_recent
    ON outcomes (seeker_id, created_at DESC)
    WHERE would_reconnect = true;
