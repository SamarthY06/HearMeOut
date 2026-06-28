-- A single system account that stands in as the "listener" for AI-companion
-- sessions, so AI sessions reuse the sessions table (listener_id is NOT NULL)
-- without nulling it everywhere. Fixed id so the code can reference it directly.
INSERT INTO accounts (id, phone_hash, role, verification_status)
VALUES ('00000000-0000-0000-0000-0000000a1c0a',
        decode('00000000000000000000000000a1c0a0', 'hex'),
        'listener', 'verified')
ON CONFLICT (id) DO NOTHING;

INSERT INTO profiles (account_id, alias, onboarded)
VALUES ('00000000-0000-0000-0000-0000000a1c0a', 'AI Companion', true)
ON CONFLICT (account_id) DO NOTHING;
