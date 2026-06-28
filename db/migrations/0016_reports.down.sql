DROP INDEX IF EXISTS idx_reports_reported;
DROP INDEX IF EXISTS idx_reports_status;
ALTER TABLE reports DROP COLUMN IF EXISTS details_redacted;
ALTER TABLE reports DROP COLUMN IF EXISTS status;
ALTER TABLE reports DROP COLUMN IF EXISTS reported_id;
