-- Dedup log for the re-engagement notification microservice. One row per
-- (day, slot) the broadcaster fires; the unique PK lets many notifier instances
-- race to claim a slot with `INSERT ... ON CONFLICT DO NOTHING` so exactly one
-- actually sends. Also a lightweight audit of what went out.
CREATE TABLE notification_broadcasts (
    day          DATE NOT NULL,
    slot         INT  NOT NULL,
    message      TEXT NOT NULL,
    device_count INT  NOT NULL DEFAULT 0,
    sent_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (day, slot)
);
