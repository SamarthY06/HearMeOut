-- Global key/value application settings, toggled by operators from the admin
-- console and read by the analysis plane. One row per setting key; an ABSENT
-- key means the feature is off (the safe default), so nothing is seeded here.
--
-- Current keys:
--   'transcription_enabled' -> 'true' | 'false'  (global call-transcription switch)
CREATE TABLE app_settings (
    key        TEXT PRIMARY KEY,
    value      TEXT        NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
