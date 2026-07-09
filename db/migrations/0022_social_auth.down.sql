-- Reverse 0022. Note: phone_hash is left NULLABLE (restoring NOT NULL would fail
-- on social accounts that never had a phone hash). The unique index is restored;
-- Postgres permits multiple NULLs under a unique index, so social rows are fine.
DROP INDEX IF EXISTS idx_accounts_provider;
CREATE UNIQUE INDEX IF NOT EXISTS idx_accounts_phone_hash ON accounts (phone_hash);

ALTER TABLE accounts
    DROP COLUMN IF EXISTS welcomed,
    DROP COLUMN IF EXISTS phone_e164,
    DROP COLUMN IF EXISTS provider_sub,
    DROP COLUMN IF EXISTS auth_provider;
