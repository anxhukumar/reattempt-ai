# Architecture

`reattempt-ai` is a single-binary Go service that ingests failed COD delivery events (NDRs) from a Transport Management System (TMS), runs a guarded multilingual chat workflow to recover deliveries, writes verified outcomes back to the TMS without double-booking, and streams live state to an operations console.

---

## 1. System Overview

```mermaid
flowchart TB
    subgraph Callers["Clients & Test Runners"]
        Client["Customer / Ops Browser<br/>(Embedded Web UI)"]
        Grader["Eval / Test Runner<br/>(/api/eval/*)"]
    end

    Caddy["Caddy 2 on Azure VM<br/>(HTTPS + flush_interval -1)"]

    subgraph App["Go Service on Azure VM (reattempt-app :8080)"]
        API["net/http Router +<br/>Per-IP Rate Limiters"]
        Broker["SSE Broker<br/>(realtime/broker.go)"]
        Engine["Agent Engine +<br/>Deterministic Guardrails"]
        Syncer["TMS Syncer<br/>(Webhook + Poller)"]
        Crypto["AES Crypto<br/>(crypto/aes.go)"]
        LLM["LLM Router<br/>(OpenAI-compat)"]
        Store["Store Layer<br/>(pgx/v5 + sqlc + goose)"]
        TMSClient["TMS Client<br/>(30 RPM + Retries + Idempotency)"]
    end

    subgraph External["External Dependencies"]
        Providers["LLM Providers<br/>1. Gemini 3.5 Flash-Lite<br/>2. Groq (gpt-oss-20b)<br/>3. Cloudflare (Llama 3.1 8B)"]
        PG[("PostgreSQL")]
        TMS["Dellivery TMS API<br/>(30 RPM, flaky 5xx)"]
    end

    Client -->|HTTPS + SSE| Caddy
    Grader -->|HTTPS| Caddy
    Caddy --> API

    API <--> Broker
    API --> Engine
    API --> Syncer

    Engine --> Broker
    Engine --> Crypto
    Engine --> LLM
    Engine --> Store
    Engine --> TMSClient
    Syncer --> Store
    Syncer --> TMSClient

    LLM --> Providers
    Store --> PG
    TMSClient <-->|REST + Idempotency-Key| TMS
    TMS -.->|Webhook POST| Caddy
```

### Runtime Flow

1. **NDR Ingestion (`internal/tms/sync.go`, `internal/api/handler_webhook.go`):** New NDRs arrive either via `POST /webhooks/tms` or through the background paginated poller (`GET /v1/ndr?status=open`, 50 items per page) to recover anything dropped by webhooks. Every ingested payload is recorded in `ndr_events` and upserted into `shipments` keyed by `awb`.
2. **Conversation Orchestration (`internal/agent/engine.go`, `internal/agent/guardrails.go`):** When a conversation starts (from a real NDR, a dashboard simulation, or `POST /api/eval/conversations`), the engine picks the opening flow based on `reason_code` and customer language. Before any customer message hits the LLM, deterministic Go guardrails run first:
   * `STOP` opt-outs are intercepted immediately, written back to the TMS, and the thread is locked without invoking the LLM.
   * PII (phone numbers, customer names, street addresses) is masked before leaving the process for LLM calls or structured logs (`content_masked` vs `content_raw`).
   * Replies are checked against business constraints (valid IST dates within the re-attempt window excluding Sundays, valid time slots, serviceable pincodes, and zero promises of refunds, discounts, or free delivery).
3. **LLM Routing and Fallback (`internal/llm/router.go`, `internal/llm/openai_compat.go`):** All models are called through a single OpenAI-compatible client behind an ordered fallback chain:
   * **Primary:** Gemini (`gemini-3.5-flash-lite`)
   * **Fallback 1:** Groq (`openai/gpt-oss-20b`)
   * **Fallback 2:** Cloudflare (`@cf/meta/llama-3.1-8b-instruct-fp8-fast`)
   * Token counts and estimated INR cost (`USD_TO_INR` and per-provider 1M token rates) are logged per message and summed onto the conversation. A daily call cap (`MAX_DAILY_LLM_CALLS`) prevents runaway spend.
4. **Idempotent TMS Write-Back (`internal/tms/dellivery.go`, `internal/tms/ratelimit.go`):** Every write goes through a per-key rate limiter (respecting the 30 RPM cap and `Retry-After`) and is tracked in `tms_write_ledger` by `idempotency_key`. On timeouts or `5xx` responses where the upstream write may have already succeeded, the client verifies shipment state before retrying so a courier run is never double-booked.
5. **Live Ops Console (`internal/realtime/broker.go`, `web/`):** The vanilla HTML/CSS/JS frontend is embedded into the Go binary via `web/embed.go` (`embed.FS`) in production and served from `WEB_DIR` during local development. The console subscribes to `/api/events/stream` and `/api/conversations/{id}/stream` over Server-Sent Events (SSE) for real-time updates, human takeover (which pauses automated replies), and timeline inspection.

---

## 2. Package Layout

```text
cmd/
  server/       HTTP server entrypoint, startup migrations, background syncer
  eval/         Local CLI harness for replaying sample conversations in memory
internal/
  agent/        Conversation state machine, guardrails, templates, Postgres & in-memory repos
  api/          net/http handlers, routing, CORS, per-IP rate limiting, static asset serving
  config/       Environment variable loading and validation
  crypto/       AES encryption for sensitive database fields
  eval/         In-memory evaluation runner and INR cost estimator
  llm/          OpenAI-compatible HTTP client and ordered multi-provider fallback router
  logging/      Structured logging via log/slog
  realtime/     In-process SSE pub/sub broker with graceful shutdown
  store/        PostgreSQL connection pool (pgx/v5), goose migrations, sqlc queries
  tms/          Live Dellivery TMS client, simulator implementation, rate limiter, syncer
web/            Split-screen Ops Console and WhatsApp-style customer chat UI (embed.FS)
```

---

## 3. Data Model (PostgreSQL)

Schema changes are managed with `goose` migrations (`internal/store/migrations/`), and queries are compiled to type-safe Go code with `sqlc` (`internal/store/queries/` into `internal/store/db/`).

```mermaid
erDiagram
    shipments ||--o{ ndr_events : "has"
    shipments ||--o{ timeline_events : "logs"
    shipments ||--o| conversations : "owns"
    shipments ||--o{ tms_write_ledger : "tracks"
    conversations ||--o{ messages : "contains"
    shipments ||--o{ messages : "references"
    brand_configs }o..o{ shipments : "configures by brand"

    shipments {
        text awb PK
        text latest_ndr_id
        text brand
        text reason_code
        text courier_remark
        int attempt_no
        timestamptz attempted_at
        text payment_mode
        int cod_amount
        text customer_name
        text customer_phone
        text preferred_language
        text address_line1
        text address_landmark
        text address_city
        text address_pincode
        jsonb items
        text ndr_status
        text resolution_action
        boolean opted_out
        boolean human_takeover
        int reminder_count
        timestamptz last_reminded_at
        timestamptz resolved_at
    }

    ndr_events {
        text ndr_id PK
        text awb FK
        text reason_code
        text courier_remark
        int attempt_no
        timestamptz attempted_at
        text source
        jsonb raw_payload
    }

    timeline_events {
        bigserial id PK
        text awb FK
        text event_type
        text actor
        text summary
        jsonb metadata
        timestamptz created_at
    }

    conversations {
        text id PK
        text awb FK
        text language
        text status
        float8 total_cost_inr
        bytea tms_api_key_enc
        jsonb pending_action
        text last_outcome
        boolean is_eval
        bytea unit_tokens_enc
    }

    messages {
        bigserial id PK
        text conversation_id FK
        text awb FK
        text sender
        text content_masked
        text content_raw
        int input_tokens
        int output_tokens
        float8 cost_inr
        timestamptz created_at
    }

    tms_write_ledger {
        text idempotency_key PK
        text awb FK
        text action
        jsonb request_payload
        text status
        int http_status
        jsonb response_body
    }

    brand_configs {
        text brand PK
        boolean allow_prepaid_switch
        int max_reattempt_days
        text support_contact
        text custom_tone
    }
```

### Table Notes

* **`shipments`**: Current state per `awb` (`open`, `resolved`, `rto`, `opted_out`, `escalated`), customer/address details, `human_takeover` flag, and reminder tracking (`reminder_count`, `last_reminded_at`). Indexed on `ndr_status`, `reason_code`, and `brand`.
* **`ndr_events`**: Append-only ingestion log keyed by `ndr_id` with the ingestion `source` (`webhook`, `backfill`, `poller`, `eval`) and raw JSON payload for traceability.
* **`timeline_events`**: Ordered per-shipment audit trail (`ndr.ingested`, `reminder.sent`, `tms.write`, `human.takeover`, `opt_out`) rendered in the Ops Console, indexed on `(awb, created_at DESC)`.
* **`conversations`**: One active thread per `awb`. Stores `pending_action` JSONB for confirmation state, `is_eval` to isolate evaluation runs, `total_cost_inr`, `tms_api_key_enc` (AES-encrypted TMS API key received on `/api/eval/conversations` so tenant keys are never stored in plaintext), and `unit_tokens_enc` (AES-encrypted token mapping state).
* **`messages`**: Stores both `content_masked` (safe for LLM history and logs) and `content_raw` (for Ops Console display), alongside per-turn token counts and `cost_inr`.
* **`tms_write_ledger`**: Persistent idempotency ledger keyed by `idempotency_key` (`pending`, `succeeded`, `failed`) so retries across HTTP errors or container restarts never double-book a TMS action.
* **`brand_configs`**: Backend policy table keyed by `brand` (`allow_prepaid_switch`, `max_reattempt_days`, `support_contact`, `custom_tone`), managed via `GET /api/brands` and `PUT /api/brands/{brand}`.

---

## 4. API Surface

* **Health and Ingestion:** `GET /api/healthz`, `POST /webhooks/tms`
* **Evaluation Hooks (Synchronous):** `POST /api/eval/conversations`, `POST /api/eval/conversations/{id}/messages`
* **Ops Console and Simulation:** `GET /api/kpis`, `GET /api/shipments`, `GET /api/shipments/{awb}`, `POST /api/shipments/{awb}/simulate`, `POST /api/shipments/{awb}/takeover`, `POST /api/shipments/{awb}/no-reply-timeout`, `POST /api/shipments/{awb}/reset`, `POST /api/admin/reset-simulations`, `POST /api/sandbox/ndr`
* **Chat and Real-Time Streams:** `POST /api/conversations/{id}/messages`, `POST /api/conversations/{id}/ops-messages`, `GET /api/conversations/{id}/stream`, `GET /api/events/stream`
* **Brand Policies:** `GET /api/brands`, `PUT /api/brands/{brand}`

Per-IP rate limits protect each class of route separately (`readLim` at 120 RPM, `chatLim` via `CHAT_API_RPM`, `evalLim` via `EVAL_API_RPM`, and `adminLim` at 5 RPM).

---

## 5. Deployment and CI/CD

* **Container Image (`Dockerfile`):** Two-stage build using `golang:1.26-alpine` to compile a static Linux/amd64 binary (`CGO_ENABLED=0`) copied into `alpine:3.21` running as non-root `appuser` (UID `10001`). Embedded web assets and SQL migrations ship inside the image.
* **Runtime Stack (`docker-compose.yml`, `Caddyfile`):** Hosted on an Azure VM running two containers on a bridge network (`reattempt-net`): `reattempt-app` (port 8080 internal) and `caddy:2-alpine` (ports 80/443). Caddy manages automatic TLS for `{$APP_DOMAIN}`, attaches security headers (HSTS, `X-Frame-Options: DENY`, `nosniff`), compresses responses, and sets `flush_interval -1` so SSE events stream without proxy buffering. Data persists in an external managed PostgreSQL instance (`DB_URL`).
* **CI/CD (`.github/workflows/`):**
  * `ci.yml` runs on PRs to `main`: installs `sqlc`, `staticcheck`, and `gosec`, regenerates `internal/store/db`, checks `gofmt`, runs `go test ./... -cover`, runs static analysis and security scanning, and verifies the Docker image builds cleanly.
  * `cd.yml` triggers on semver tags (`v*`) pointing to commits on `main`, generates `sqlc` code, builds and pushes `linux/amd64` images to Docker Hub, and deploys to the Azure VM over SSH using a dedicated deploy key and verified `known_hosts`.

---

## 6. Key Engineering Trade-offs

| Decision | Choice Made | Why and What Was Traded Off |
| :--- | :--- | :--- |
| **Modular Go monolith + `embed.FS` UI** | Single Go binary serving API, background poller, SSE broker, and vanilla JS frontend. | Eliminates Node build pipelines, CORS headaches, and inter-service hops for a fast 5-day build. Trades away independent frontend/backend scaling, which is easy to split later if traffic requires it. |
| **PostgreSQL ledger over Redis/in-memory dedup** | Persist `tms_write_ledger` and `ndr_events` directly in Postgres. | Survives container restarts and deployments with ACID guarantees and zero extra infrastructure to maintain. Slightly higher write latency than Redis, which is negligible next to 30 RPM TMS calls and LLM latency. |
| **SSE over WebSockets** | Unidirectional SSE (`GET /api/events/stream`, `GET /api/conversations/{id}/stream`) plus normal `POST` endpoints for writes. | Works cleanly through standard HTTP/TLS proxies (just `flush_interval -1` in Caddy), auto-reconnects in browsers, and keeps the server stateless on the write path. Sufficient since ops-to-server actions are low-frequency HTTP calls. |
| **Deterministic Go guardrails + lightweight LLMs** | Enforce PII masking, `STOP` opt-outs, date/slot validation, pincode checks, and anti-promise rules in Go code around fast models (`gemini-3.5-flash-lite` with Groq and Cloudflare fallbacks). | Keeps unit cost well below the ₹10/resolved target and prevents prompt injection from bypassing safety rules. Trades away some conversational flexibility in favor of strict predictability. |
| **Repository interface for Postgres vs. in-memory** | Separate `repo_postgres.go` (production) and `repo_memory.go` + `tms/simulator.go` (`cmd/eval` CLI). | Lets the local CLI replay all 300 sample conversations rapidly without spinning up a database or burning live TMS quota. Keeps evaluation isolated from live production data. |
| **Encrypted per-conversation eval keys** | Encrypt `tms_api_key` using AES (`internal/crypto/aes.go`) into `tms_api_key_enc` when received via `/api/eval/conversations`. | Supports multi-tenant automated test keys across stateless multi-turn HTTP requests without leaving credentials in plaintext in Postgres. Requires managing a stable `ENCRYPTION_KEY` in the runtime environment. |
| **Webhook + backup poller** | Listen on `POST /webhooks/tms` while also running a paced paginated poller deduplicated by `awb`/`ndr_id`. | Protects the 30-minute contact SLA when the legacy TMS silently drops webhooks, while sharing the same 30 RPM token bucket so polling never starves live write-backs. |
| **Backend-first brand configuration** | Built the `brand_configs` schema and `GET/PUT /api/brands` API ahead of a dedicated settings screen in the Ops Console. | Prioritized shipping reliable recovery flows, human takeover, and live metrics first; adding a brand settings UI later requires only frontend wiring against the existing endpoints. |
