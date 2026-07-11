-- WhatsApp-style call events in the chat thread. Every message now carries a
-- kind. It defaults to 'text' so all existing rows (and every normal chat write)
-- keep working untouched. System call-event rows (kind='call_event') are posted
-- by the server when a voice call starts/ends: `event` is 'call_started' or
-- 'call_ended' and `duration_sec` carries the call length (seconds) when known.
-- The client renders these as a centered system chip instead of a chat bubble.
ALTER TABLE messages
    ADD COLUMN kind         TEXT NOT NULL DEFAULT 'text',
    ADD COLUMN event        TEXT,
    ADD COLUMN duration_sec INTEGER;

-- At most one of each call event per session. This makes the server-side insert
-- idempotent (INSERT ... ON CONFLICT DO NOTHING) so a retry, a double "end", or
-- both participants ending never double-posts a chip. Partial so it only
-- constrains system call-event rows and never normal chat.
CREATE UNIQUE INDEX idx_messages_call_event
    ON messages (session_id, event)
    WHERE kind = 'call_event';
