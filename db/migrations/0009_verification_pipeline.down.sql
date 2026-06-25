DROP INDEX IF EXISTS idx_verifications_pending;
ALTER TABLE verifications DROP COLUMN IF EXISTS content_type;

ALTER TABLE profiles
    DROP COLUMN IF EXISTS prompts,
    DROP COLUMN IF EXISTS about;

DROP INDEX IF EXISTS idx_accounts_verification;
ALTER TABLE accounts DROP COLUMN IF EXISTS verification_status;
