BEGIN;

CREATE TYPE event_status AS ENUM (
    'pending',
    'delivering',
    'delivered',
    'failed'
);

CREATE TABLE tenants (
    id          UUID PRIMARY KEY,
    name        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT tenants_name_not_blank CHECK (btrim(name) <> '')
);

CREATE TABLE endpoints (
    id                  UUID PRIMARY KEY,
    tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    url                 TEXT NOT NULL,
    encrypted_secret    BYTEA,
    enabled             BOOLEAN NOT NULL DEFAULT TRUE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    CONSTRAINT endpoints_url_not_blank CHECK (btrim(url) <> '')
);

CREATE INDEX endpoints_tenant_id_idx ON endpoints (tenant_id, created_at DESC);

CREATE TABLE events (
    id                  UUID PRIMARY KEY,
    tenant_id           UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    endpoint_id         UUID NOT NULL,
    idempotency_key     TEXT,
    payload             JSONB NOT NULL,
    headers             JSONB NOT NULL DEFAULT '{}'::jsonb,
    status              event_status NOT NULL DEFAULT 'pending',
    attempt_count       INTEGER NOT NULL DEFAULT 0,
    next_attempt_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    lease_owner         TEXT,
    lease_expires_at    TIMESTAMPTZ,
    last_error_code     TEXT,
    last_error_message  TEXT,
    delivered_at        TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, endpoint_id)
        REFERENCES endpoints (tenant_id, id)
        ON DELETE RESTRICT,
    CONSTRAINT events_attempt_count_nonnegative CHECK (attempt_count >= 0),
    CONSTRAINT events_payload_object_or_array CHECK (jsonb_typeof(payload) IN ('object', 'array')),
    CONSTRAINT events_headers_object CHECK (jsonb_typeof(headers) = 'object'),
    CONSTRAINT events_lease_consistent CHECK (
        (lease_owner IS NULL AND lease_expires_at IS NULL)
        OR (lease_owner IS NOT NULL AND lease_expires_at IS NOT NULL)
    )
);

CREATE UNIQUE INDEX events_tenant_idempotency_key_uidx
    ON events (tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;

CREATE INDEX events_claim_idx
    ON events (next_attempt_at, created_at)
    WHERE status = 'pending';

CREATE INDEX events_expired_lease_idx
    ON events (lease_expires_at)
    WHERE status = 'delivering';

CREATE INDEX events_tenant_cursor_idx
    ON events (tenant_id, created_at DESC, id DESC);

CREATE TABLE delivery_attempts (
    id                  BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    event_id            UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    attempt_number      INTEGER NOT NULL,
    started_at          TIMESTAMPTZ NOT NULL,
    finished_at         TIMESTAMPTZ,
    response_status     INTEGER,
    error_code          TEXT,
    duration_ms         INTEGER,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (event_id, attempt_number),
    CONSTRAINT delivery_attempt_number_positive CHECK (attempt_number > 0),
    CONSTRAINT delivery_response_status_valid CHECK (
        response_status IS NULL OR response_status BETWEEN 100 AND 599
    ),
    CONSTRAINT delivery_duration_nonnegative CHECK (
        duration_ms IS NULL OR duration_ms >= 0
    )
);

CREATE INDEX delivery_attempts_event_idx
    ON delivery_attempts (event_id, attempt_number DESC);

COMMIT;
