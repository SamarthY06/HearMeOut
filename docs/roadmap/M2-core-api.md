# M2 - Core Domain & API

## Objective
Model the core domain (profiles, listeners, sessions) and expose typed APIs, backed by the Postgres schema. Implement the session lifecycle state machine.

## Why it matters
This is the backbone the realtime, matching, calling, and mobile layers all call into. The contracts defined here drive the generated mobile client.

## Dependencies
- M0 (DB, server, CI), M1 (identity + auth middleware).

## Scope
In: Protobuf/Connect-Go services, Postgres schema + migrations + sqlc, session lifecycle, listener catalog, anonymity serializers, OpenAPI/codegen.
Out: realtime transport (M3), matching logic (M4), media (M5).

## Task breakdown
1. Protobuf definitions in `proto/` for profiles, listeners, sessions; generate Connect-Go (gRPC + HTTP/JSON).
2. Postgres schema + migrations (golang-migrate): `accounts`, `profiles`, `listeners`, `sessions`, `reports`, `verifications` with indexes (incl. partial index on verified listeners) and partitioning plan for `sessions`.
3. sqlc queries + generated Go; wire PgBouncer.
4. Sessions service implementing the state machine: Requested -> Ringing -> Active -> Ended/Cancelled/Dropped (transitions server-authoritative + idempotent).
5. Listener catalog API: filter by topic/language, only verified, only safe fields.
6. Profiles API: alias, languages, topics.
7. Anonymity serializers: strip PII; clients only ever get `{uuid, alias, topics, rating}`.
8. Generate the mobile API client from the contracts.

## Technical design notes
- See architecture/lld.md for schema, API list, and the state-machine diagram.
- Keep modules isolated behind interfaces (sessions does not import matching internals, etc.).
- Migrations run in CI against an ephemeral DB; forward-only.

## Deliverables
- Domain APIs (profiles, listeners, sessions) + tests.
- Versioned schema + migrations.
- Generated mobile API client.

## Exit criteria
- Session lifecycle is callable and unit/integration tested through all transitions.
- Listener catalog returns only safe, verified fields.
- Migrations apply cleanly in CI.

## Risks
- Over-modeling early - keep the schema minimal and privacy-first; resist adding identifying fields.
