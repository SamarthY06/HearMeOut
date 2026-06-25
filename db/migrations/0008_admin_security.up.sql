-- Harden the admin plane against takeover: TOTP two-factor auth and
-- brute-force lockout on the admins table.

ALTER TABLE admins
    ADD COLUMN totp_secret    TEXT,                 -- base32 TOTP secret (null until enrolled)
    ADD COLUMN totp_enabled   BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN failed_attempts INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN locked_until   TIMESTAMPTZ;          -- set while locked out

-- Audit rows already exist (admin_audit). Add an IP column for the read view so
-- operators can spot anomalous access locations.
ALTER TABLE admin_audit
    ADD COLUMN ip TEXT;
