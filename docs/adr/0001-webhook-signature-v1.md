# ADR 0001: Versioned HMAC signatures for webhook delivery

- Status: accepted
- Date: 2026-08-11
- Owners: StreamForge maintainers
- Roadmap: Milestone 0, HMAC request signing with secret-safe logs

## Context

Webhook receivers need a way to determine whether a request was created by StreamForge and whether its body or delivery identity changed in transit. TLS protects the connection to the configured endpoint, but it does not give the application a portable proof that it can validate after a reverse proxy terminates TLS.

The first runnable StreamForge slice has one process-wide delivery configuration. Durable endpoint records and encrypted per-endpoint secrets arrive in later milestones. This decision therefore defines a protocol that works with a process-wide secret today and can be applied to endpoint-scoped secrets without changing the wire format later.

The protocol must account for these failure and attack modes:

- an attacker changes a JSON body while preserving valid JSON;
- an attacker substitutes the visible event identifier;
- a captured valid request is replayed later;
- a caller supplies headers that look like trusted StreamForge metadata;
- proxies normalize header casing or ordering;
- a delivery attempt is retried with a new timestamp;
- sender and receiver clocks differ slightly;
- a secret is accidentally written through string formatting or structured logs;
- a key must be rotated without an instantaneous cutover;
- future signature algorithms need a migration path.

## Decision

When `SIGNING_SECRET` is non-empty, StreamForge signs every outbound webhook attempt with HMAC-SHA256. An empty value disables signing for backward-compatible local development.

The secret must contain between 32 and 4096 bytes. The lower bound discourages low-entropy operator-selected values. The upper bound rejects accidental file or document injection and limits memory use. Operators should generate the value with a cryptographically secure random source and deliver it using their platform secret manager.

`SIGNING_KEY_ID` identifies the active secret to receivers. It is public metadata, not key material. Valid identifiers contain 1–128 ASCII letters, digits, dots, underscores, or hyphens. Signing-enabled startup fails if the identifier is invalid.

### Request headers

Each signed attempt carries:

```text
X-StreamForge-Signature: v1=<64 lowercase hexadecimal characters>
X-StreamForge-Timestamp: <UTC Unix seconds>
X-StreamForge-Key-Id: <configured identifier>
X-StreamForge-Event-ID: <stable event identifier>
```

Header names are case-insensitive under HTTP. Receivers should use their HTTP framework's normal case-insensitive lookup. Header values must be interpreted exactly as supplied; trimming or normalizing a key identifier changes the signed message.

### Canonical message

The input to HMAC-SHA256 is the following byte sequence:

```text
v1 + "\n" +
key_id + "\n" +
unix_timestamp + "\n" +
event_id + "\n" +
raw_request_body
```

All prefix fields use ASCII. The body is the exact byte slice written to the HTTP request. StreamForge does not parse, normalize, indent, compact, or re-encode JSON before signing. There is no trailing newline unless one is already present in the body.

Including `v1` in both the canonical message and signature header prevents a digest from being reinterpreted under a future protocol. Including the key identifier binds key selection to the digest. Including timestamp and event ID prevents either header from being changed without detection.

HTTP method and URL are intentionally absent. The first API supports only POST delivery, and intermediaries may rewrite a host or path in valid deployments. Endpoint binding may be added in a future version if the endpoint data model provides a stable canonical destination.

### Signature encoding

The digest is encoded as lowercase hexadecimal and prefixed with `v1=`:

```text
v1=<hex(HMAC-SHA256(secret, canonical_message))>
```

Hex is less compact than base64 but has no padding or alphabet variants and is easy to inspect across languages. Receivers must require exactly 32 decoded digest bytes and use a constant-time comparison function.

### Known test vector

Implementations can use this vector to confirm interoperability:

```text
secret:     0123456789abcdef0123456789abcdef
key id:     key-2026-08
timestamp:  1786449600
event id:   event-123
body:       {"order_id":"42"}
signature:  v1=48f8b1d94319382b4c16852d81e13255780df99293311de7c441006e8078d7c7
```

The body in the vector is 17 raw ASCII bytes and has no trailing newline.

## Receiver verification procedure

A receiver should perform these steps in order:

1. Read and retain the raw request body with a bounded size limit.
2. Require one value for each signature protocol header.
3. Require a recognized signature version.
4. Parse the timestamp as non-negative base-10 Unix seconds.
5. Reject timestamps older than the receiver's replay window.
6. Reject timestamps too far ahead of the receiver clock.
7. Resolve `X-StreamForge-Key-Id` to an active secret.
8. Reconstruct the canonical message from unmodified header values and raw body.
9. Decode the hexadecimal digest and require exactly 32 bytes.
10. Compare expected and provided digests in constant time.
11. Atomically record the event ID as processed before acknowledging success.

The bundled Go package exposes `signing.Verify` for protocol tests and internal use. Its default verification policy accepts signatures no older than five minutes and no more than 30 seconds in the future. Receivers may choose a narrower window if their delivery latency and clock synchronization allow it.

Signature verification proves possession of the shared secret and integrity of covered fields. Replay rejection is a receiver state-management responsibility. An event ID cache or durable idempotency record must live at least as long as the maximum accepted signature age.

## Sender failure handling

Signing happens after the HTTP request is constructed and before any network call. If signing fails:

- the worker does not send an unsigned fallback request;
- the failure is classified as non-retryable for that event;
- the event transitions to failed after its current attempt;
- the error contains no secret bytes;
- operators receive the event ID and a categorized signing error through existing logs.

Configuration errors are rejected at startup. This avoids accepting events into an in-memory queue when the service cannot create the configured authentication proof.

Each retry is signed again with the current attempt time. A receiver therefore evaluates freshness per attempt, while `X-StreamForge-Event-ID` remains stable for idempotency. The attempt counter is not covered by v1 because event identity and exact body are sufficient for receiver deduplication; adding it later would require a versioned protocol change.

## Header ownership

Event ingestion rejects headers owned by the delivery protocol, including content length, content type, host, user agent, event ID, attempt number, signature, timestamp, and key ID. Delivery code also writes protocol headers after caller-provided headers as defense in depth.

This prevents a tenant from making an unsigned deployment appear signed, selecting a receiver key, forging an event identity, or confusing logs and downstream middleware. Applications can still attach ordinary topic, trace, or business headers within the documented count and size limits.

## Secret handling

The configuration package parses secret material into an opaque value. Common string, Go-syntax, and structured logging renderings produce `[REDACTED]`. The signer clones the bytes during construction so later configuration copies cannot mutate its key.

The service logs only whether signing is enabled and the public key identifier. It never logs the raw secret, canonical message, digest input, or payload. Error messages report validation categories and length constraints without echoing rejected input.

This is defense in depth, not a replacement for deployment controls. Operators must:

- source the secret from a managed secret store;
- avoid command-line arguments and shell history;
- prevent secret values from entering Compose files or Git;
- restrict secret read access to the service identity;
- rotate after suspected disclosure;
- ensure crash dumps and diagnostics are access-controlled.

## Rotation procedure

Rotation uses overlapping receiver support:

1. Generate a new independent secret and a new key identifier.
2. Add both to receiver key stores while keeping the old key active.
3. Deploy receivers and verify they recognize the new identifier.
4. update `SIGNING_SECRET` and `SIGNING_KEY_ID` in StreamForge's secret/config stores.
5. Restart or roll out StreamForge instances.
6. Observe successful verification under the new identifier.
7. Keep the old receiver key through the maximum retry and replay retention windows.
8. Remove and destroy the old secret.

The single-process milestone performs one active-key cutover. A future endpoint secret model can support dual signing or endpoint-by-endpoint rotation without changing v1 verification.

## Deployment and rollback

Signing is opt-in. A safe deployment is:

1. release receiver verification code in observe-only mode;
2. configure the secret and key identifier on both sides;
3. enable signing on StreamForge;
4. confirm signature success metrics or receiver logs;
5. enforce receiver rejection of missing or invalid signatures.

To roll back before receivers require signatures, clear `SIGNING_SECRET` and restart StreamForge. Once receivers enforce signatures, rollback must instead restore the previous application version with a valid secret or temporarily relax receiver enforcement. Never silently send unsigned requests after an internal signing error.

## Security properties and limits

The design provides:

- request-body integrity;
- event-ID and timestamp integrity;
- sender authentication based on shared-secret possession;
- algorithm version negotiation;
- key-selection support for rotation;
- bounded replay validation when paired with receiver state.

The design does not provide:

- payload confidentiality beyond TLS;
- protection after a shared secret is compromised;
- automatic replay storage at the receiver;
- tenant isolation while the process uses one global secret;
- endpoint URL binding;
- non-repudiation, because either shared-secret holder can create a signature.

Later milestones introduce encrypted per-endpoint secrets, secret rotation records, audit events, SSRF defenses, and tenant isolation. Those additions should retain this wire format unless experience demonstrates a concrete need for v2.

## Alternatives considered

### Sign only the body

Rejected because an attacker could substitute event identity or freshness metadata while retaining a valid body digest. Stable event identity is necessary for receiver idempotency.

### Include selected HTTP headers in canonical form

Rejected for v1 because proxies and frameworks disagree on whitespace, duplicate values, ordering, and casing. A short fixed prefix plus raw body has fewer interoperability traps.

### Use asymmetric signatures

Ed25519 would avoid sharing signing capability with receivers and may be appropriate later. It adds key distribution and rotation infrastructure beyond the first milestone. HMAC-SHA256 is widely available and adequate when each endpoint eventually receives an isolated secret.

### Use JWT or HTTP Message Signatures

JWT wraps payload claims rather than naturally authenticating an arbitrary raw body. HTTP Message Signatures is more comprehensive but significantly increases canonicalization and implementation complexity. Neither is required for the current webhook interoperability target.

### Base64-encode the digest

Rejected because hexadecimal has one unambiguous representation and simpler copy/paste diagnostics. The additional 20 characters per request are operationally negligible.

### Retry signing failures

Rejected for the in-process signer because its failures are deterministic configuration or input errors. Retrying would delay failure and consume worker capacity without changing the result. A future remote key-management signer may introduce an explicitly retryable error class for transient KMS outages.

## Consequences

Receivers gain a stable, versioned verification contract and a test vector. StreamForge remains backward compatible when signing is not configured. Enabling signing adds one SHA-256 HMAC operation per delivery attempt and three headers, which is negligible compared with network I/O.

Operators must manage and rotate a shared secret. Receivers must retain raw request bytes until verification and maintain replay/idempotency state. Because the current secret is process-wide, this feature is a secure protocol foundation rather than the final multi-tenant secret architecture.
