-- Sticky presence. A listener's online state is a DURABLE flag (is_online),
-- toggled only by an explicit go-online / go-offline (or logout). Candidacy now
-- gates on this flag rather than a heartbeat TTL, so a listener stays online
-- across app navigation/background until they manually toggle off. The Redis
-- pool is a fast cache of this truth and is rebuilt from is_online on restart.
--
-- online_since records when they last went online (null when offline), so the
-- mobile availability toggle can hydrate its "online for N minutes" state.

ALTER TABLE listeners ADD COLUMN is_online    BOOLEAN     NOT NULL DEFAULT false;
ALTER TABLE listeners ADD COLUMN online_since TIMESTAMPTZ;
