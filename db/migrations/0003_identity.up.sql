-- Dual-mode identity: every account is one anonymous identity that can act as
-- both seeker and listener. Role is no longer a lock (kept on accounts only as
-- a legacy default); listener capability = a verified row in `listeners`.

CREATE TYPE gender_type AS ENUM ('female', 'male', 'nonbinary', 'undisclosed');

ALTER TABLE profiles
    ADD COLUMN gender    gender_type,
    ADD COLUMN onboarded BOOLEAN NOT NULL DEFAULT false;
