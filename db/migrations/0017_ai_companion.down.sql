-- Postgres can't DROP a value from an enum; the 'ai'/'ai_charge' values are left
-- in place on rollback (harmless — nothing references them once the feature is off).
SELECT 1;
