-- Optional free-text intent a seeker shares when starting a session ("what's
-- on your mind"), surfaced to the listener and retained for safety auditing.
ALTER TABLE sessions ADD COLUMN intent TEXT;
