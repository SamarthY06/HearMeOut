ALTER TABLE verifications DROP COLUMN IF EXISTS social_handle;
ALTER TABLE accounts DROP COLUMN IF EXISTS email_verified;
ALTER TABLE accounts DROP COLUMN IF EXISTS email;
