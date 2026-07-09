-- Social sign-in (Google / Apple) replaces phone-OTP as the account identity.
-- Identity moves from phone_hash to (auth_provider, provider_sub). The phone
-- number becomes a validated CONTACT attribute (phone_e164), not the key. Email
-- now arrives already-verified from the provider, so email_verified is set on
-- creation (the old email-OTP gate is thus auto-satisfied). `welcomed` guards
-- the one-time welcome email.

ALTER TABLE accounts
    ADD COLUMN auth_provider TEXT,
    ADD COLUMN provider_sub  TEXT,
    ADD COLUMN phone_e164    TEXT,
    ADD COLUMN welcomed      BOOLEAN NOT NULL DEFAULT false;

-- phone_hash is no longer the identity: allow NULL and drop its uniqueness.
ALTER TABLE accounts ALTER COLUMN phone_hash DROP NOT NULL;
DROP INDEX IF EXISTS idx_accounts_phone_hash;

-- New identity key: at most one account per (provider, subject).
CREATE UNIQUE INDEX idx_accounts_provider
    ON accounts (auth_provider, provider_sub)
    WHERE provider_sub IS NOT NULL;
