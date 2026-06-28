ALTER TABLE listeners DROP COLUMN IF EXISTS accepted_count;
ALTER TABLE listeners DROP COLUMN IF EXISTS offered_count;
DROP TABLE IF EXISTS outcomes;
