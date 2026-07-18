-- Permanent, bidirectional never-match pairs. Distinct from the soft,
-- user-toggleable `blocks` table: filing a report creates an IMMUTABLE
-- never-match so the two accounts are never paired again by the matcher and
-- disappear from each other's reconnect graph ("Your People"). Evidence is
-- retained, never deleted: report_id keeps the FK to the originating report (and
-- through it the encrypted messages) so moderators can always review the case.
--
-- The pair is stored CANONICALLY (a_id < b_id) so a single row covers both
-- directions and a re-report is inherently idempotent (the primary key is the
-- ordered pair). reason records why the bar exists.
CREATE TABLE never_match (
    a_id       UUID        NOT NULL REFERENCES accounts(id),
    b_id       UUID        NOT NULL REFERENCES accounts(id),
    reason     TEXT,
    report_id  UUID        REFERENCES reports(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (a_id, b_id),
    CHECK (a_id < b_id)
);

-- The primary key already indexes lookups by a_id; add the mirror index so a
-- lookup of an account's never-match partners is fast from the b_id side too.
CREATE INDEX idx_never_match_b ON never_match (b_id);
