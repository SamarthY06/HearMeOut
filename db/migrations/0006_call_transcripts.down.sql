ALTER TABLE moderation_flags DROP COLUMN IF EXISTS transcript_segment_id;
DROP TABLE IF EXISTS transcript_segments;
