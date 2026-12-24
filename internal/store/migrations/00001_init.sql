-- +goose Up

-- State per shipment.
CREATE TABLE shipments (
    awb                TEXT PRIMARY KEY,
    latest_ndr_id      TEXT NOT NULL,
    brand              TEXT NOT NULL,
    reason_code        TEXT NOT NULL,
    courier_remark     TEXT NOT NULL DEFAULT '',
    attempt_no         INT NOT NULL DEFAULT 1,
    attempted_at       TIMESTAMPTZ NOT NULL,
    payment_mode       TEXT NOT NULL DEFAULT 'COD',
    cod_amount         INT NOT NULL DEFAULT 0,

    -- Customer & address
    customer_name      TEXT NOT NULL,
    customer_phone     TEXT NOT NULL,
    preferred_language TEXT,
    address_line1      TEXT NOT NULL,
    address_landmark   TEXT NOT NULL DEFAULT '',
    address_city       TEXT NOT NULL,
    address_pincode    TEXT NOT NULL,
    items              JSONB NOT NULL DEFAULT '[]'::jsonb,

    -- Lifecycle state
    ndr_status         TEXT NOT NULL DEFAULT 'open', -- open | resolved | rto | opted_out | escalated
    resolution_action  TEXT,                         -- reattempt | address_update | prepaid | rto | opt_out
    opted_out          BOOLEAN NOT NULL DEFAULT FALSE,
    human_takeover     BOOLEAN NOT NULL DEFAULT FALSE,
    reminder_count     INT NOT NULL DEFAULT 0,
    last_reminded_at   TIMESTAMPTZ,
    resolved_at        TIMESTAMPTZ,

    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_shipments_ndr_status ON shipments (ndr_status);
CREATE INDEX idx_shipments_reason_code ON shipments (reason_code);
CREATE INDEX idx_shipments_brand ON shipments (brand);

-- Immutable ingestion log.
CREATE TABLE ndr_events (
    ndr_id         TEXT PRIMARY KEY,
    awb            TEXT NOT NULL REFERENCES shipments(awb) ON DELETE CASCADE,
    reason_code    TEXT NOT NULL,
    courier_remark TEXT NOT NULL DEFAULT '',
    attempt_no     INT NOT NULL DEFAULT 1,
    attempted_at   TIMESTAMPTZ NOT NULL,
    source         TEXT NOT NULL, -- webhook | backfill | poller | eval
    raw_payload    JSONB NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_ndr_events_awb ON ndr_events (awb);

-- Per-shipment audit timeline shown in the Ops Console.
CREATE TABLE timeline_events (
    id          BIGSERIAL PRIMARY KEY,
    awb         TEXT NOT NULL REFERENCES shipments(awb) ON DELETE CASCADE,
    event_type  TEXT NOT NULL, -- ndr.ingested | reminder.sent | tms.write | human.takeover | opt_out
    actor       TEXT NOT NULL, -- system | agent | ops | customer
    summary     TEXT NOT NULL,
    metadata    JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_timeline_events_awb_created ON timeline_events (awb, created_at DESC);

-- 1 active conversation per AWB.
CREATE TABLE conversations (
    id            TEXT PRIMARY KEY,
    awb           TEXT NOT NULL UNIQUE REFERENCES shipments(awb) ON DELETE CASCADE,
    language      TEXT NOT NULL DEFAULT 'en',
    status        TEXT NOT NULL DEFAULT 'active', -- active | closed | escalated | opted_out
    total_cost_inr DOUBLE PRECISION NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Chat turns + token/cost tracking.
CREATE TABLE messages (
    id              BIGSERIAL PRIMARY KEY,
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    awb             TEXT NOT NULL REFERENCES shipments(awb) ON DELETE CASCADE,
    sender          TEXT NOT NULL, -- customer | agent | ops | system
    content_masked  TEXT NOT NULL,
    content_raw     TEXT NOT NULL,
    input_tokens    INT NOT NULL DEFAULT 0,
    output_tokens   INT NOT NULL DEFAULT 0,
    cost_inr        DOUBLE PRECISION NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_messages_conversation_id ON messages (conversation_id, created_at ASC);

-- Prevents double-booking TMS writes across retries/restarts.
CREATE TABLE tms_write_ledger (
    idempotency_key TEXT PRIMARY KEY,
    awb             TEXT NOT NULL REFERENCES shipments(awb) ON DELETE CASCADE,
    action          TEXT NOT NULL,
    request_payload JSONB NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending', -- pending | succeeded | failed
    http_status     INT,
    response_body   JSONB,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_tms_write_ledger_awb ON tms_write_ledger (awb);

-- +goose Down
DROP TABLE IF EXISTS tms_write_ledger;
DROP TABLE IF EXISTS messages;
DROP TABLE IF EXISTS conversations;
DROP TABLE IF EXISTS timeline_events;
DROP TABLE IF EXISTS ndr_events;
DROP TABLE IF EXISTS shipments;