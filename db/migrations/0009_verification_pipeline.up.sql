-- Account-level identity (selfie) verification. This is the single source of
-- truth for whether a human may browse or connect. NULL = not yet submitted.
ALTER TABLE accounts
    ADD COLUMN verification_status verification_status;
CREATE INDEX idx_accounts_verification ON accounts (verification_status);

-- Rich profile fields shared by seekers and listeners: a general "about me"
-- and conversation-starter prompts (array of {q,a} objects).
ALTER TABLE profiles
    ADD COLUMN about   TEXT,
    ADD COLUMN prompts JSONB NOT NULL DEFAULT '[]'::jsonb;

-- The verifications table (declared in 0001 but previously unused) now stores
-- selfie submissions: doc_type='selfie', doc_ref=<object storage key>.
ALTER TABLE verifications
    ADD COLUMN content_type TEXT;
CREATE INDEX idx_verifications_pending ON verifications (account_id, created_at DESC)
    WHERE decision IS NULL;
