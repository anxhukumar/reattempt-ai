# reattempt-ai

[![CI](https://github.com/anxhukumar/reattempt-ai/actions/workflows/ci.yml/badge.svg)](https://github.com/anxhukumar/reattempt-ai/actions/workflows/ci.yml)
[![Live Demo](https://img.shields.io/badge/Live%20Demo-reattempt--ai.duckdns.org-16A34A?style=flat-square)](https://reattempt-ai.duckdns.org)
[![Go](https://img.shields.io/badge/Go-1.26-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![PostgreSQL](https://img.shields.io/badge/PostgreSQL-pgx%20%2B%20sqlc-4169E1?style=flat-square&logo=postgresql&logoColor=white)](https://www.postgresql.org/)
[![Docker](https://img.shields.io/badge/Docker-Compose-2496ED?style=flat-square&logo=docker&logoColor=white)](https://www.docker.com/)
[![Caddy](https://img.shields.io/badge/Caddy-Auto%20HTTPS-1F88C0?style=flat-square&logo=caddy&logoColor=white)](https://caddyserver.com/)
[![SSE](https://img.shields.io/badge/Realtime-SSE-0F766E?style=flat-square)](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events)

`reattempt-ai` is a single-binary Go service and operations console built to recover failed cash-on-delivery (COD) deliveries (NDRs) over a WhatsApp-style chat interface. It syncs failed delivery events from a Transport Management System (TMS), runs a guarded multilingual recovery flow in English, Hinglish, Hindi, and Tamil, writes verified outcomes back to the TMS without double-booking, and streams live updates to an ops dashboard.

**[Live Ops Console](https://reattempt-ai.duckdns.org)** | **[Discovery & Scoping](docs/discovery.md)** | **[System Architecture](ARCHITECTURE.md)**

![Ops Console Dashboard](docs/images/ops-console-dashboard.png)

---

## Live Demo and Test Access

* **URL:** https://reattempt-ai.duckdns.org
* **Access:** Open for testing with no login required.
* **What you can test right away:**
  * Filter shipments by status (`Open`, `Resolved`, `RTO`, `Escalated`, `Opted Out`), failure reason, brand, or search query.
  * Expand any shipment and click **Simulate Conversation** to open the split-screen Ops POV / Customer POV view, then reply in English, Hinglish, Hindi script, or Tamil.
  * Click **Take Control** to pause automated replies and message the customer directly as an ops agent.
  * Test guardrails: reply `STOP` for an immediate opt-out, or ask for a discount/refund to verify policy checks.
  * Inspect the per-shipment event timeline and live KPI cards (open NDRs, resolved rate, RTO/escalated, cost per rescue, metered LLM calls).
* **Admin route:** `POST /api/admin/reset-simulations` requires the `X-Admin-Token` header matching `ADMIN_TOKEN`.
* **Evaluation hooks:** `POST /api/eval/conversations` and `POST /api/eval/conversations/{id}/messages` are enabled by default on the live deployment.

---

## Walkthrough

### Split-Screen Ops Monitoring & Multilingual Customer Chat
Side-by-side view of the Ops Console (with live cost tracking, `Take Control`, `No-Reply Check`, and `Logs`) alongside the customer's WhatsApp-style thread in native Hindi script.

![Split-Screen Ops and Customer Chat](docs/images/split-screen-chat.png)

### Verified TMS Write-Back & Audit Timeline
Once the buyer confirms a re-attempt, address fix, prepaid switch, or RTO, the agent writes back idempotently to the TMS, updates the shipment status, records conversation cost, and logs every step in the timeline.

![Resolved Shipment and Audit Timeline](docs/images/shipment-resolved-timeline.png)

---

## Feature Status

| Area | Status | Notes |
| :--- | :--- | :--- |
| **Discovery & Scoping (`docs/discovery.md`)** | Complete | Stakeholders, manual workflow pain points, 4-week pilot KPIs, scope boundaries, and risk mitigations. |
| **TMS Integration** | Complete | Per-key 30 RPM token bucket, `Retry-After` handling, jittered backoff on `5xx`, paginated polling (`50/page`) paired with `POST /webhooks/tms`, and persistent idempotent write-backs via `tms_write_ledger`. |
| **Multilingual Conversation Agent** | Complete | Reason-aware openers and replies in English, Roman Hinglish, Hindi (Devanagari), and Tamil; structured flows for reschedule (IST date + slot), address fix with pincode check, prepaid switch, refusal/not-ordered, abuse handling, and 1-reminder cap. |
| **Write-Back & Timeline** | Complete | Writes re-attempts, address updates, prepaid switches, opt-outs, and RTO confirmations back to the TMS; logs every action in `timeline_events`. |
| **Ops Console** | Complete | Embedded split-screen web UI with live Server-Sent Events (SSE), shipment filters, full chat + timeline view, human takeover, and KPI cards. |
| **Safety & Privacy** | Complete | Deterministic Go PII masking before LLM prompts and logs, hard refusal of refund/discount/free-delivery promises, pre-LLM `STOP` opt-out interceptor, and AES encryption for per-conversation eval TMS keys. |
| **Offline Eval Harness (`cmd/eval`)** | Complete | Local CLI tool that replays the 300 sample conversations in memory against any OpenAI-compatible LLM with checkpointing, outcome accuracy breakdown, and INR cost per rescued shipment. |
| **Per-Brand Configuration** | Backend Complete | `brand_configs` table and `GET/PUT /api/brands` API endpoints are live (per-brand tone, prepaid toggle, max re-attempt days, support contact); Ops Console settings UI is planned next. |
| **Pincode Check & Script Replies** | Complete | Live pincode serviceability validation prior to address writes; native Hindi (Devanagari) and Tamil script support. |
| **Outbound Voice Calling** | Planned | Deferred to post-pilot phase in favor of chat reliability, idempotency, and ops takeover. |

---

## Tech Stack

* **Backend:** Go 1.26 (`net/http`), PostgreSQL (`pgx/v5`), `sqlc`, `goose` migrations
* **Frontend:** Vanilla HTML, CSS, and JavaScript embedded into the Go binary via `embed.FS` (live updates over SSE)
* **LLM Routing:** OpenAI-compatible client with ordered fallback:
  1. **Primary:** Gemini (`gemini-3.5-flash-lite`)
  2. **Fallback 1:** Groq (`openai/gpt-oss-20b`)
  3. **Fallback 2:** Cloudflare Workers AI (`@cf/meta/llama-3.1-8b-instruct-fp8-fast`)
* **Deployment & CI/CD:** Multi-stage Docker (`alpine:3.21`), Docker Compose, Caddy 2 (automatic HTTPS), Azure VM, GitHub Actions (`sqlc`, `gofmt`, `go test`, `staticcheck`, `gosec`, Docker build and SSH deploy)

---

## Local Setup

### Prerequisites

* Go 1.26+
* PostgreSQL 15+
* [`sqlc`](https://sqlc.dev/) (`go install github.com/sqlc-dev/sqlc/cmd/sqlc@latest`)

### 1. Clone and Configure Environment

```bash
git clone [https://github.com/anxhukumar/reattempt-ai.git](https://github.com/anxhukumar/reattempt-ai.git)
cd reattempt-ai
cp .env.example .env
```

Fill in `.env` (see [`.env.example`](.env.example)) with your PostgreSQL URL (`DB_URL`), 32-byte `ENCRYPTION_KEY`, `ADMIN_TOKEN`, TMS settings, and at least the `LLM_PRIMARY_*` credentials.

> **Offline demo mode:** Set `TMS_MODE=simulator` in `.env` to run locally with the built-in in-memory TMS simulator without a live TMS key. Set `TMS_MODE=dellivery` with `TMS_BASE_URL` and `TMS_API_KEY` to connect to the hosted TMS sandbox.

### 2. Generate Database Code (`sqlc`)

Generated files under `internal/store/db` are excluded from Git and must be generated before building or running:

```bash
sqlc generate
```

### 3. Run the Server

Migrations in `internal/store/migrations/` run automatically on startup via `goose`:

```bash
go run ./cmd/server
```

The app starts on `http://localhost:8080` (or the `PORT` set in `.env`).

### Running Tests and Docker

```bash
# Run unit tests with coverage
sqlc generate
go test ./... -cover

# Build and run container locally
sqlc generate
docker build -t reattempt-ai:local .
docker run --env-file .env -p 8080:8080 reattempt-ai:local
```

---

## API Reference

### Synchronous Evaluation Hooks

Both endpoints are enabled by default and return replies only after any TMS write-back completes.

**1. Start a conversation for a shipment NDR**

```bash
curl -X POST [https://reattempt-ai.duckdns.org/api/eval/conversations](https://reattempt-ai.duckdns.org/api/eval/conversations) \
  -H "Content-Type: application/json" \
  -d '{
    "awb": "DEL123456789",
    "tms_api_key": "your-sandbox-key"
  }'
```

Response (`200 OK`):

```json
{
  "conversation_id": "conv_...",
  "messages": [
    { "text": "..." }
  ]
}
```

**2. Deliver a customer reply**

```bash
curl -X POST [https://reattempt-ai.duckdns.org/api/eval/conversations/](https://reattempt-ai.duckdns.org/api/eval/conversations/)<conversation_id>/messages \
  -H "Content-Type: application/json" \
  -d '{
    "text": "kal shaam 4 baje bhej dena"
  }'
```

Response (`200 OK`):

```json
{
  "messages": [
    { "text": "..." }
  ]
}
```

### Service Endpoints

<details>
<summary>View all HTTP & SSE endpoints</summary>

| Method & Path | Description |
| :--- | :--- |
| `GET /api/healthz` | Health check endpoint. |
| `POST /webhooks/tms` | Receives TMS NDR webhook events. |
| `GET /api/kpis` | Live pilot metrics (contacted, resolved, rescued %, time to resolve). |
| `GET /api/shipments` | Filterable list of shipments and current NDR status. |
| `GET /api/shipments/{awb}` | Shipment details, conversation history, and full event timeline. |
| `POST /api/shipments/{awb}/simulate` | Starts a demo customer conversation for a shipment. |
| `POST /api/shipments/{awb}/takeover` | Toggles Human Takeover (pauses/resumes automated AI replies). |
| `POST /api/shipments/{awb}/no-reply-timeout` | Triggers the single reminder / escalation flow for unresponsive buyers. |
| `POST /api/shipments/{awb}/reset` | Resets a single shipment simulation. |
| `POST /api/admin/reset-simulations` | Resets all simulations (requires `X-Admin-Token` header). |
| `POST /api/sandbox/ndr` | Creates a demo NDR event for testing. |
| `POST /api/conversations/{id}/messages` | Sends a simulated customer message from the web UI. |
| `POST /api/conversations/{id}/ops-messages` | Sends a manual ops agent message during human takeover. |
| `GET /api/conversations/{id}/stream` | SSE stream for a single conversation. |
| `GET /api/events/stream` | Global SSE stream for live Ops Console updates. |
| `GET /api/brands` | Lists per-brand configuration policies. |
| `PUT /api/brands/{brand}` | Creates or updates a brand's policy (`allow_prepaid_switch`, `max_reattempt_days`, `support_contact`, `custom_tone`). |

</details>

---

## Local CLI Evaluation Harness

The CLI in `cmd/eval` replays `test/sample_conversations.jsonl` in memory (via `agent.NewMemoryRepo` and `tms.NewSimulatorTMSClient`) against any OpenAI-compatible model, checkpoints results to `test/eval_results.jsonl`, and prints outcome accuracy by action and language along with estimated INR cost per rescued shipment.

```bash
go run ./cmd/eval \
  --base-url "[https://generativelanguage.googleapis.com/v1beta/openai](https://generativelanguage.googleapis.com/v1beta/openai)" \
  --api-key "$EVAL_LLM_API_KEY" \
  --model "gemini-3.5-flash-lite" \
  --input-price 0.10 \
  --output-price 0.40 \
  --limit 30 \
  --stratified=true \
  --rpm 6
```

**Key flags:**
* `--dataset`: Input JSONL file (default `test/sample_conversations.jsonl`).
* `--out`: Checkpoint/output JSONL file (default `test/eval_results.jsonl`; resumes automatically and skips transient rate-limit failures).
* `--base-url`, `--api-key`, `--model`: Bring-your-own OpenAI-compatible credentials (or `EVAL_LLM_BASE_URL`, `EVAL_LLM_API_KEY`, `EVAL_LLM_MODEL`).
* `--input-price`, `--output-price`, `--usd-inr`: Token pricing (USD per 1M tokens) and FX rate (default `93.0`) for INR cost calculation.
* `--limit`, `--stratified`: Run a subset evenly sampled across gold actions (`--limit 0` runs all 300).
* `--rpm`: Pace turns per minute for free-tier limits (`0` = unlimited).
* `--retry-failed`: Re-run cases that previously failed in the checkpoint file.

---

## AI Usage Log

* **Development:** AI coding assistants were used to speed up documentation drafting, CI/CD troubleshooting (`sqlc` build hooks and SSH deploy debugging), and edge-case brainstorming; all architecture, Go code, schema design, and live testing were authored and verified by hand.
* **Runtime Metering:** Every production LLM turn logs input/output tokens and estimated INR cost to `messages` and `conversations.total_cost_inr`, bounded by `MAX_DAILY_LLM_CALLS`.
