# StreamForge production roadmap

This roadmap is the source of truth for autonomous development. Work proceeds from the earliest incomplete milestone. Each pull request must close a coherent slice, preserve backward compatibility unless explicitly documented, and include tests.

## Definition of production-ready

StreamForge reaches `v1.0.0` only when it has durable storage, horizontal scaling, secure multi-tenancy, measurable SLOs, reproducible deployment, disaster recovery documentation, and a completed load-test report.

## Milestone 0 — Runnable vertical slice

- [x] Strict HTTP event ingestion.
- [x] Bounded in-memory queue.
- [x] Concurrent webhook workers.
- [x] Retryable status classification.
- [x] Unit and race-test CI.
- [x] Container image and local Compose environment.
- [x] Add HMAC request signing with secret-safe logs.
- [ ] Add retry jitter and `Retry-After` handling.
- [ ] Add in-memory event status lookup endpoint.
- [ ] Add deterministic clock and ID interfaces throughout the core.

## Milestone 1 — Durable PostgreSQL core

- [ ] Introduce `pgx/v5` connection pool with health checks.
- [ ] Implement versioned migrations and migration CI.
- [ ] Persist events and delivery attempts transactionally.
- [ ] Claim work with leases and `FOR UPDATE SKIP LOCKED`.
- [ ] Recover expired leases after worker crashes.
- [ ] Add idempotent event creation keys.
- [ ] Add cursor pagination and tenant-scoped status queries.
- [ ] Add retention jobs and safe batch deletion.
- [ ] Add repository integration tests with Testcontainers.

## Milestone 2 — Authentication and tenant isolation

- [ ] Model tenants, applications, endpoints, and API keys.
- [ ] Store only hashed API keys and support key rotation.
- [ ] Enforce tenant ownership in every repository query.
- [ ] Add role-based administration endpoints.
- [ ] Add per-tenant quotas and token-bucket rate limiting.
- [ ] Add per-endpoint concurrency and circuit breakers.
- [ ] Add immutable security audit events.
- [ ] Document threat model and abuse cases.

## Milestone 3 — Secure delivery

- [ ] Encrypt webhook secrets at rest with envelope encryption.
- [ ] Sign payloads with timestamped HMAC signatures.
- [ ] Prevent DNS rebinding and private-network SSRF.
- [ ] Support explicit egress allowlists.
- [ ] Add replay protection guidance and verification SDK example.
- [ ] Redact credentials and sensitive headers from logs.
- [ ] Support mTLS endpoint configuration.
- [ ] Add secret and dependency scanning to CI.

## Milestone 4 — Kafka and outbox pipeline

- [ ] Add transactional outbox records during ingestion.
- [ ] Publish through an idempotent Kafka producer.
- [ ] Implement partitioning that preserves endpoint ordering.
- [ ] Build consumer groups with bounded in-flight work.
- [ ] Add inbox deduplication for control-plane events.
- [ ] Handle poison messages with a dead-letter topic.
- [ ] Add lag, rebalance, and saturation metrics.
- [ ] Document delivery ordering guarantees.

## Milestone 5 — Observability and SLOs

- [ ] Add OpenTelemetry traces, metrics, and propagation.
- [ ] Expose Prometheus RED and queue saturation metrics.
- [ ] Propagate correlation IDs without trusting unsafe input.
- [ ] Define availability and delivery-latency SLOs.
- [ ] Add Grafana dashboards and alert rules.
- [ ] Add structured error taxonomy and operator runbooks.
- [ ] Verify logs never contain payloads or secrets by default.

## Milestone 6 — Deployment and reliability

- [ ] Build a minimal, signed multi-architecture container.
- [ ] Add Helm chart with secure defaults.
- [ ] Configure probes, disruption budgets, and topology spread.
- [ ] Add zero-downtime database migration procedure.
- [ ] Add backup, restore, and point-in-time recovery drills.
- [ ] Add graceful draining during Kubernetes termination.
- [ ] Add canary release and rollback documentation.
- [ ] Produce Terraform example for a reference environment.

## Milestone 7 — Performance validation

- [ ] Build reproducible k6 ingestion scenarios.
- [ ] Build a controllable webhook sink for failure injection.
- [ ] Measure throughput, p50, p95, p99, and saturation.
- [ ] Test retry storms and slow endpoint isolation.
- [ ] Test database failover and Kafka unavailability.
- [ ] Document capacity model and scaling thresholds.
- [ ] Remove avoidable allocations identified by profiles.

## Milestone 8 — Public API and release

- [ ] Publish OpenAPI 3.1 specification.
- [ ] Generate a Go client and provide curl examples.
- [ ] Add compatibility and deprecation policy.
- [ ] Add changelog automation and semantic releases.
- [ ] Complete security review and remediate findings.
- [ ] Publish architecture decision records.
- [ ] Tag `v1.0.0` with reproducible artifacts.

## Daily development policy

1. Read the current repository, open pull requests, CI state, and this roadmap.
2. Fix a broken main branch or failing active pull request before starting new scope.
3. Choose one coherent production capability from the earliest incomplete milestone.
4. Target at least 500 substantive changed lines across implementation, tests, migrations, and documentation when the scope justifies it.
5. Never pad files, duplicate code, add generated vendor output, or split statements to satisfy a line count.
6. Run or reason through formatting, vet, tests, race tests, and build checks.
7. Open a Draft PR explaining design, risks, verification, and the exact roadmap items advanced.
8. Do not claim production readiness until every definition-of-done item is verified.
