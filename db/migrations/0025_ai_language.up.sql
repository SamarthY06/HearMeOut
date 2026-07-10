-- AI companion language preference. When a user picks Hindi in the app, the
-- companion should speak Hindi too; English mode leaves the bot free to match
-- the user (English or Hinglish). Persisted per account, server-only, relayed to
-- the agent via the internal context endpoint. NULL means "match the user".
ALTER TABLE accounts ADD COLUMN ai_language TEXT;
