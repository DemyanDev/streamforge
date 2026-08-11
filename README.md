# StreamForge

StreamForge is a production-oriented, multi-tenant event delivery platform written in Go. It accepts events over HTTP, queues them with bounded concurrency, and delivers them to customer webhooks with deterministic retries and explicit lifecycle state.

> Status: active development. The first milestone provides a runnable in-memory vertical slice. PostgreSQL durability, transactional outbox processing, authentication, and observability are tracked in [ROADMAP.md](ROADMAP.md).

## Why this project exists

Reliable webhook delivery looks simple until real systems introduce partial failures, duplicate messages, slow consumers, retry storms, tenant isolation, secret rotation, and operational limits. StreamForge is designed to make those failure modes visible and testable.

The project deliberately grows as one coherent system rather than as unrelated daily demos. Every change must improve a production capability, include tests, and preserve a runnable main branch.

## Current capabilities

- HTTP ingestion through `POST /v1/events`.
- Strict request validation and a 1 MiB payload limit.
- Bounded in-memory queue with context-aware backpressure.
- Configurable concurrent delivery workers.
- Retry policy for transport errors, HTTP 408, HTTP 429, and HTTP 5xx.
- Exponential backoff with a bounded exponent.
- Per-delivery event and attempt headers.
- Optional timestamped HMAC-SHA256 webhook signatures.
- Health and readiness endpoints.
- Structured JSON logs and graceful shutdown.
- Race-enabled tests and static analysis in CI.
- PostgreSQL schema prepared for durable event and attempt storage.

## Architecture

```text
Client -> HTTP API -> Event validation -> Queue -> Worker pool -> Webhook endpoint
                                  |                    |
                                  +---- lifecycle -----+
```

The in-memory queue is an intentional first milestone, not the final persistence design. The production path will replace it with PostgreSQL-backed claiming using `FOR UPDATE SKIP LOCKED`, while Kafka integration will provide optional high-throughput fan-out.

## Quick start

Requirements:

- Go 1.24 or newer; or
- Docker 26+.

Run locally:

```bash
go run ./cmd/streamforge
```

Submit an event:

```bash
curl --request POST http://localhost:8080/v1/events \
  --header 'Content-Type: application/json' \
  --data '{
    "tenant_id": "acme",
    "endpoint": "https://httpbin.org/post",
    "payload": {"order_id": "42", "state": "created"},
    "headers": {"X-Topic": "orders.created"}
  }'
```

Expected response:

```json
{
  "id": "f84e9a42d43948c7896aab6451487c2f",
  "status": "pending",
  "created_at": "2026-08-11T12:00:00Z"
}
```

Check service state:

```bash
curl http://localhost:8080/healthz
curl http://localhost:8080/readyz
```

## Configuration

| Variable | Default | Purpose |
|---|---:|---|
| `HTTP_ADDRESS` | `:8080` | HTTP listen address |
| `QUEUE_CAPACITY` | `1024` | Maximum buffered events |
| `WORKER_CONCURRENCY` | `8` | Concurrent delivery workers |
| `DELIVERY_TIMEOUT` | `10s` | Timeout for one HTTP attempt |
| `MAX_DELIVERY_ATTEMPTS` | `5` | Maximum attempts per event |
| `RETRY_BASE_BACKOFF` | `250ms` | Initial retry delay |
| `SHUTDOWN_TIMEOUT` | `15s` | Graceful shutdown deadline |
| `SIGNING_SECRET` | empty | HMAC secret; signing is disabled when empty and enabled at 32–4096 bytes |
| `SIGNING_KEY_ID` | `primary` | Public key identifier included with signed requests |

Durations use Go syntax such as `500ms`, `10s`, or `2m`.

Generate a signing secret outside shell history and inject it through the deployment secret manager. For local development, one option is:

```bash
openssl rand -hex 32
```

The hexadecimal output contains 64 ASCII bytes and satisfies the minimum length. Do not commit the value to `.env`, Compose overrides, or source control.

## Development

```bash
make test
make race
make vet
make build
```

The CI workflow runs formatting verification, `go vet`, unit tests, race detection, and a binary build. A pull request must keep every check green.

## API contract

### `POST /v1/events`

Request fields:

- `tenant_id`: required tenant identifier.
- `endpoint`: required absolute HTTP or HTTPS destination.
- `payload`: required JSON payload, up to 1 MiB.
- `headers`: optional delivery headers; HTTP transport and all `X-StreamForge-*` protocol headers are reserved and rejected.

Successful requests return HTTP `202 Accepted`. Validation failures return HTTP `422`, malformed JSON returns HTTP `400`, and overload or shutdown returns HTTP `503`.

### Operational endpoints

- `GET /healthz`: process liveness.
- `GET /readyz`: ability to accept new events.

## Security posture

The current milestone validates schemes, prevents caller-controlled protocol headers, and can authenticate outbound webhook bodies with timestamped HMAC-SHA256. It is not ready for untrusted public traffic yet. Before the first production release the roadmap still requires:

- authenticated tenant-scoped API keys;
- encrypted webhook secrets with rotation;
- DNS-aware SSRF protection and egress allowlists;
- durable per-endpoint signing secrets, rotation, and receiver-side replay storage;
- per-tenant rate and concurrency limits;
- dependency, secret, container, and SAST scanning.

## Delivery semantics

StreamForge targets at-least-once delivery. Consumers must use the stable `X-StreamForge-Event-ID` value as an idempotency key. Exactly-once delivery across an HTTP boundary is not claimed because the receiver may commit a request while the acknowledgement is lost.

## Webhook signature verification

Set `SIGNING_SECRET` to enable signing for every outbound webhook request. StreamForge adds these headers:

| Header | Meaning |
|---|---|
| `X-StreamForge-Signature` | `v1=` followed by a lowercase hexadecimal HMAC-SHA256 digest |
| `X-StreamForge-Timestamp` | UTC Unix timestamp in seconds for this delivery attempt |
| `X-StreamForge-Key-Id` | Non-secret identifier from `SIGNING_KEY_ID` |
| `X-StreamForge-Event-ID` | Stable event identifier, also covered by the signature |

The signed byte sequence is constructed without JSON re-encoding:

```text
v1\n
<key-id>\n
<unix-timestamp>\n
<event-id>\n
<raw-request-body>
```

The final newline shown before `<raw-request-body>` is part of the canonical prefix. No newline is appended after the request body. The signature is:

```text
v1=<hex(HMAC-SHA256(secret, canonical-bytes))>
```

A receiver must read the raw body before decoding it, parse the timestamp as an integer, reject stale or excessively future timestamps, reconstruct the canonical bytes, and compare digests in constant time. A five-minute maximum age and 30-second future clock skew are reasonable starting values. Persist processed event IDs for at least the accepted replay window; a valid signature alone does not prevent replay.

For rotation, deploy receivers with both old and new secrets, assign a new `SIGNING_KEY_ID`, then update StreamForge to the new secret and identifier. Remove the old receiver key only after the maximum delivery and replay windows have elapsed. See [the signature protocol decision](docs/adr/0001-webhook-signature-v1.md) for the exact contract, test vector, failure handling, and rollback procedure.

## Contributing

Read [AGENTS.md](AGENTS.md) before changing the repository. Daily automated changes are AI-assisted and must remain substantive, reviewable, tested, and connected to the production roadmap. Generated filler and activity-only commits are prohibited.

## License

MIT License. See [LICENSE](LICENSE).
