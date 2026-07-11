-- Per-role agreement acceptance. A single account can be both a seeker and a
-- listener, so the two acceptances are independent. The seeker agreement is
-- accepted at onboarding; the listener agreement/responsibilities are accepted
-- at verification. NULL means "not yet accepted"; the timestamp doubles as the
-- audit record of when the user consented.
ALTER TABLE accounts
    ADD COLUMN seeker_agreement_accepted_at   TIMESTAMPTZ,
    ADD COLUMN listener_agreement_accepted_at TIMESTAMPTZ;
