-- AI Companion (speech-to-speech fallback when no human is free). Reuses the
-- call infra: a LiveKit agent joins as the AI participant. Billing is metered
-- per minute from the seeker's wallet (the platform's first margin line).

-- New session mode + ledger kind for the per-minute AI charge. (Values are only
-- ADDED here, never used in this same migration, so this is txn-safe on PG12+.)
ALTER TYPE session_mode ADD VALUE IF NOT EXISTS 'ai';
ALTER TYPE ledger_kind ADD VALUE IF NOT EXISTS 'ai_charge';
