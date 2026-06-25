-- One device row per (account, platform) so push-token registration upserts.
CREATE UNIQUE INDEX idx_device_tokens_account_platform
    ON device_tokens (account_id, platform);
