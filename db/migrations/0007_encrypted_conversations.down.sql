DROP TABLE IF EXISTS safety_verdicts;

ALTER TABLE moderation_flags ALTER COLUMN snippet SET NOT NULL;

ALTER TABLE transcript_segments DROP COLUMN IF EXISTS key_id;
ALTER TABLE transcript_segments DROP COLUMN IF EXISTS text_nonce;
ALTER TABLE transcript_segments DROP COLUMN IF EXISTS text_cipher;

ALTER TABLE messages DROP COLUMN IF EXISTS key_id;
ALTER TABLE messages DROP COLUMN IF EXISTS body_nonce;
ALTER TABLE messages DROP COLUMN IF EXISTS body_cipher;
