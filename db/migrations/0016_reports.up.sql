-- User reporting + blocking. The reports/blocks tables exist (0001); add the
-- fields the moderation queue + matching need.

ALTER TABLE reports ADD COLUMN reported_id UUID REFERENCES accounts(id);
ALTER TABLE reports ADD COLUMN status TEXT NOT NULL DEFAULT 'open'; -- open|reviewing|resolved
ALTER TABLE reports ADD COLUMN details_redacted BOOLEAN NOT NULL DEFAULT false;

-- Admin queue: open reports, newest first.
CREATE INDEX idx_reports_status ON reports (status, created_at DESC);
CREATE INDEX idx_reports_reported ON reports (reported_id);
