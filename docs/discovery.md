# Discovery & Scoping Note — Dellivery NDR Recovery Pilot

**Client Sponsor:** Ritu Malhotra, Head of Last-Mile Operations, Dellivery  
**Engagement:** 5-Day Forward Deployed Engineering (FDE) Pilot (`reattempt-ai`)

---

## 1. Users & Stakeholders

| Stakeholder | Role & Context | Core Need |
| :--- | :--- | :--- |
| **Ritu Malhotra (Head of Last-Mile Ops)** | Owns pilot RTO outcomes, brand retention, and unit economics | Cut pilot RTO rate from **31% to under 24%**, see live conversations and rescue metrics by Friday, and keep AI cost **under ₹10 per resolved shipment** for finance. |
| **Fatima (NDR Desk Lead) & 40-Person Gurugram Desk** | Currently calls failed COD buyers manually from spreadsheets | Stop dialing routine NDRs too late; view every automated chat, handle unresponsive orders (after 1 reminder), and take over any conversation seamlessly. |
| **Karan (TMS Engineer) & Couriers** | Runs the legacy TMS feeding the courier app | Respect 30 RPM/key limits, poll alongside flaky webhooks, validate pincodes before writes, and **never double-book re-attempts** (couriers get penalised). |
| **End Customers (COD Buyers)** | Receive failed COD deliveries across India | Fast resolution within **30 minutes** on chat in **English**, **Hinglish (Roman)**, **Hindi (Devanagari)**, or **Tamil**. |
| **D2C Brands & Legal/Finance** | Losing **₹150–₹200 in two-way freight per RTO** and churning | Higher conversion with zero unauthorized promises (no refunds, discounts, or free delivery), zero phone numbers/addresses in third-party AI logs, and strict `STOP` compliance. |

---

## 2. Today's Process & Pain Points

1. **High First-Attempt COD Failures:** ~18% of COD shipments fail on attempt one (`customer_unreachable`, `wrong_address`, `not_ordered`, `refused`, or cash not ready), triggering an NDR in the TMS.
2. **Manual Spreadsheet Calling:** The 40-person NDR desk in Gurugram works off spreadsheets and calls buyers manually.
3. **Where It Breaks:**
   * **Low, late contact rate:** The desk reaches only **~35%** of NDR customers—often *after* the courier has already marked the parcel for return.
   * **Heavy RTO & brand churn:** Pilot brands sit at a **31% RTO rate**, losing **₹150–₹200 per RTO** in two-way freight and leaving Dellivery over RTO losses.
   * **Language, abuse & promise risk:** North Indian buyers reply in Roman Hinglish, older UP/Bihar buyers in Hindi script, and Tamil Nadu buyers in Tamil. Angry/abusive chats drain agents, and a past 10% discount offer resulted in a brand chargeback.
   * **Fragile legacy TMS:** 30 RPM/key cap, 50/page pagination, intermittent `5xx` errors, and silently dropped webhooks. A prior vendor retried a reschedule without idempotency, double-booking a courier's run and causing courier penalties.

---

## 3. Success Metrics (4-Week Pilot Targets)

### Primary Business KPIs
* **RTO Rate (Pilot Brands):** Reduce from **31% baseline to below 24%**.
* **Re-attempt Delivery Success Rate:** **Above 70%** of rescheduled or address-corrected parcels successfully delivered on the next courier run.
* **Median Time to Resolve:** **Under 2 hours** from NDR creation to TMS write-back.
* **First-Contact SLA:** Reach **100% of open NDRs within 30 minutes** of the failed attempt.

### Operational, Cost & Compliance Guardrails
* **LLM Cost per Resolved Shipment:** Total LLM spend across *all* chats ÷ resolved shipments — **hard ceiling ≤ ₹10/resolved** (target: ₹0.50–₹2.50 with lightweight models).
* **Desk Workload & Resolved %:** Track Contacted, Resolved, Resolved %, and Human Takeover / Escalation rate live on the Ops Console.
* **Zero-Tolerance Compliance:** 0 customer phone numbers or addresses sent to third-party AI APIs/logs, 100% immediate `STOP` opt-out execution, 0 refund/discount/free-delivery promises, and 0 duplicate courier bookings.

---

## 4. Scope vs. Non-Scope (5-Day FDE Pilot)

### In Scope (Shipping by Friday)
* **Resilient TMS Sync & Write-Back:** Per-key 30 RPM token-bucket limiter (`Retry-After` aware), webhook listener paired with paginated polling (`GET /v1/ndr?status=open`, 50/page) to cover dropped webhooks, `5xx` exponential backoff, and deterministic `Idempotency-Key` + `GET /v1/shipments/{awb}` check before retrying dropped write responses so the courier app stays accurate without double-booking.
* **Multilingual Chat Agent (WhatsApp-Style Web UI):** Reason-aware openers and replies in English, Hinglish, Hindi script, and Tamil.
* **Structured Recovery Flows:**
  * *Reschedule:* Collect date (**today to +3 days IST, no Sundays**) and slot (**morning, afternoon, or evening**), confirm back, then write to TMS.
  * *Address Fix:* Collect **house number, landmark, and pincode**; validate via `GET /v1/pincodes/{pincode}` before writing back.
  * *COD Not Ready:* Offer switch to **prepaid** (TMS sends the payment link).
  * *"Never Ordered" / Refusal:* Gently check if a family member ordered; if customer insists or refuses, confirm politely and mark RTO—never argue.
  * *Silence & Abuse:* Send **at most 1 reminder**, then hand off to the Gurugram desk; close politely on abuse.
* **Deterministic Guardrails:** Mask phone numbers, names, and addresses in Go *before* LLM prompts and logs; intercept `STOP` pre-LLM to call `/opt-out` and lock the thread; block promises of refunds, discounts, or free delivery.
* **Ops Console:** Filterable open/closed NDR list, full chat + per-shipment event timeline, **Human Takeover** (pauses AI), live KPI cards, and basic per-brand config.
* **Offline Eval Harness:** Replay the 300 sample chats to report outcome accuracy and ₹ cost per resolved shipment.

### Non-Scope (Explicitly Deferred)
* **Live WhatsApp Business API / Meta Template Approvals:** Exceeds 5-day pilot timeline; built behind a decoupled `Channel` interface so WhatsApp/Twilio plugs in cleanly post-pilot.
* **Outbound Voice Calling:** Deferred beyond the 5-day core build to prioritize chat reliability, write-back idempotency, and ops takeover.
* **Payment Processing, Refunds, Discounts & Free Delivery:** Payment links stay owned by the TMS on prepaid switches; commercial concessions are strictly forbidden.
* **TMS Modernization or Enterprise Auth/RBAC:** Delivered as a single modular Go monolith with thin provider adapters rather than re-architecting Dellivery's TMS.

---

## 5. Risks & Mitigations

| Risk | Impact | Mitigation |
| :--- | :--- | :--- |
| **Dropped webhooks from TMS** | Missed 30-min SLA; silent RTOs | Combine `ndr.created` webhooks with a paced backup poller (`status=open`, 50/page) deduplicated by `awb`. |
| **Dropped response on a succeeded write** | Double-booked re-attempt & **courier penalties** | Attach deterministic `Idempotency-Key` to every `POST`; on timeout/`5xx`, inspect `GET /v1/shipments/{awb}` before retrying. |
| **30 RPM exhaustion & `5xx` bursts** | Stalled write-backs or failed evaluations | Shared per-key token-bucket limiter in the TMS client, paced backfill, `Retry-After` handling on `429`, and jittered backoff on `5xx`. |
| **Phone numbers or addresses in AI logs** | Legal violation / pilot shutdown | Deterministically redact phone numbers, street addresses, and names in Go before LLM calls and structured logs; re-hydrate only for TMS writes and Ops Console views. |
| **Unauthorized promises or invalid slots** | Brand chargebacks or rejected TMS writes | Enforce code-level validation: reject Sunday/out-of-window dates, require `morning/afternoon/evening`, verify pincodes via `/v1/pincodes/{pincode}`, and block refund/discount/free-delivery phrases. |
| **Ignored `STOP` or reminder spam** | Legal liability & customer backlash | Pre-LLM deterministic `STOP` interceptor calling `/opt-out`; hard DB cap of 1 reminder before escalating to Fatima's desk. |
| **Fake reschedules inflating short-term metrics** | Re-attempt success drops below 70% target | Require explicit buyer confirmation before writing to TMS and track actual next-run delivery success in Week 1–4 pilot monitoring. |
