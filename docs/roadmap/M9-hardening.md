# M9 - Hardening & Scale

## Objective
Prove the system meets capacity and reliability targets and is production-ready: load/chaos testing, autoscaling, call-quality SLOs, security review, and disaster recovery.

## Why it matters
"Takes lots of user requests" must be demonstrated, not assumed. This milestone turns a working app into a dependable service.

## Dependencies
- M0-M6 (the full core path). Benefits from M7/M8 being in place.

## Scope
In: load + soak + spike + chaos testing, autoscaling, call-quality dashboards/alerts, security review, DR/backup runbooks, cost review.
Out: new features.

## Task breakdown
1. Define explicit capacity targets (concurrent calls, concurrent chats, requests/sec) - see scaling-and-capacity.md.
2. Load testing: k6 for HTTP + WebSocket (auth, matching, chat fan-out); LiveKit load tester for concurrent relayed audio.
3. Soak tests (hours) + spike tests; identify the real ceiling and bottlenecks.
4. Autoscaling: HPA for control plane + Centrifugo; media-node scaling playbook; pre-warm for peak (late-night).
5. Call-quality observability: dashboards + alerts for setup time, ICE failure rate, MOS, jitter, loss, dropped/rejoin rates.
6. Security review: pen-test checklist, TURN credential abuse, rate limits, JWT/refresh handling, access controls, dependency/vuln scan.
7. DR: Postgres backups + PITR + tested restore; documented runbooks; chaos tests (kill a media node, drop a Redis replica) to verify failover.
8. Cost review: confirm hosting stays within target; optimize.

## Technical design notes
- Track the SLOs listed in latency-and-reliability.md.
- Chaos tests should be repeatable and run in staging.

## Deliverables
- Load/chaos test reports, capacity numbers, call-quality dashboards, security checklist results, DR runbooks.

## Exit criteria
- Meets the defined capacity target with healthy SLOs.
- Failover verified (media node + Redis replica scenarios).
- Security checklist passed; no critical vulns.
- Documented, tested restore procedure.

## Risks
- Discovering a scaling bottleneck late - mitigate by load-testing incrementally during earlier milestones where possible.
