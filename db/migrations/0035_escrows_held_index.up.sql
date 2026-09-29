-- The session escrow reconciler scans fees still held past a grace window.
-- Held rows are a tiny, short-lived subset of a table that grows with every
-- call, so a partial index keeps that scan cheap as history accumulates.
CREATE INDEX IF NOT EXISTS idx_escrows_held_created ON escrows (created_at) WHERE state = 'held';
