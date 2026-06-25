ALTER TABLE admin_audit DROP COLUMN IF EXISTS ip;

ALTER TABLE admins
    DROP COLUMN IF EXISTS locked_until,
    DROP COLUMN IF EXISTS failed_attempts,
    DROP COLUMN IF EXISTS totp_enabled,
    DROP COLUMN IF EXISTS totp_secret;
