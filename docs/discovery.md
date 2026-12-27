# Discovery and Scoping Note: Dellivery NDR Recovery Pilot

**Client Sponsor:** Ritu Malhotra, Head of Last-Mile Operations, Dellivery  
**Engagement:** 5-Day Forward Deployed Engineering Pilot (`reattempt-ai`)

---

## 1. Users and Stakeholders

| Stakeholder | Role and Context | Primary Need |
| :--- | :--- | :--- |
| **Ritu Malhotra (Head of Last-Mile Ops)** | Owns pilot RTO outcomes, brand retention, and unit economics | Bring pilot RTO rate down from **31% to under 24%**, see live chats and rescue metrics by Friday, and keep AI cost **under ₹10 per resolved shipment**. |
| **Fatima (NDR Desk Lead) and 40-Person Gurugram Desk** | Calls failed COD buyers manually from spreadsheets today | Stop dialing routine NDRs too late, review automated chats in one place, handle unresponsive orders after one reminder, and take over any thread directly. |
| **Karan (TMS Engineer) and Couriers** | Maintains the legacy TMS that feeds the courier app | Stay within the 30 RPM per-key cap, handle dropped webhooks via polling, validate pincodes before writes, and **never double-book a re-attempt** (couriers get penalized). |
| **End Customers (COD Buyers)** | Receive failed COD deliveries across India | Quick resolution within **30 minutes** over chat in **English**, **Hinglish (Roman)**, **Hindi (Devanagari)**, or **Tamil**. |
| **D2C Brands, Legal, and Finance** | Losing **₹150 to ₹200 in two-way freight per RTO** | Better delivery conversion with zero unauthorized promises (no refunds, discounts, or free delivery), no phone numbers or addresses in third-party AI logs, and immediate `STOP` opt-outs. |

---

## 2. Current Process and Pain Points

1. **High First-Attempt COD Failures:** Roughly 18% of COD orders fail on attempt one (`customer_unreachable`, `wrong_address`, `not_ordered`, `refused`, or cash not ready), creating an NDR in the TMS.
2. **Manual Spreadsheet Calling:** The 40-person NDR desk in Gurugram works off spreadsheets and calls buyers by hand.
3. **Where the Workflow Breaks:**
   * **Low and late reach:** The desk connects with only **~35%** of NDR buyers, often after the courier has already marked the parcel for return.
   * **Heavy RTO cost and churn:** Pilot brands sit at a **31% RTO rate**, losing **₹150 to ₹200 per RTO** in two-way freight and leaving Dellivery over the losses.
   * **Language spread, abuse, and promise risk:** North Indian buyers often reply in Roman Hinglish, older UP/Bihar buyers in Hindi script, and Tamil Nadu buyers in Tamil. Abusive threads burn out agents, and a past 10% discount promise triggered a brand chargeback.
   * **Fragile legacy TMS:** The API enforces 30 RPM per key, paginates at 50 items per page, throws intermittent `5xx` errors, and silently drops webhooks. A previous vendor retried a reschedule without idempotency, double-booking a courier run and causing penalties.

---

## 3. Success Metrics (4-Week Pilot Targets)

### Primary Business KPIs
* **Pilot RTO Rate:** Reduce from the **31% baseline to under 24%**.
* **Re-attempt Delivery Success Rate:** **Above 70%** of rescheduled or address-corrected parcels delivered on the next courier run.
* **Median Time to Resolve:** **Under 2 hours** from NDR creation to TMS write-back.
* **First-Contact SLA:** Reach **100% of open NDRs within 30 minutes** of the failed delivery attempt.

### Operational, Cost, and Safety Guardrails
* **LLM Cost per Resolved Shipment:** Total LLM spend across all chats divided by resolved shipments, capped at **₹10 or less per resolved shipment** (targeting ₹0.50 to ₹2.50 with lightweight models).
* **Ops Visibility:** Track Contacted, Resolved, Rescued %, Median Time to Resolve, and Human Takeover rate live in the Ops Console.
* **Strict Safety Rules:** Zero customer phone numbers or street addresses sent to third-party LLM APIs or logs, 100% immediate `STOP` opt-out handling, zero refund/discount/free-delivery promises, and zero duplicate courier bookings.

---

## 4. Scope and Non-Scope (5-Day Pilot)

### In Scope
* **TMS Sync and Write-Back:** Per-key 30 RPM rate limiting (`Retry-After` aware), paginated polling (`GET /v1/ndr?status=open`, 50/page) paired with webhook ingestion to catch dropped events, exponential backoff on `5xx`, and idempotent write-backs (`Idempotency-Key` plus state checks before retrying dropped write responses) so couriers are never double-booked.
* **Multilingual Chat Agent (WhatsApp-Style Web UI):** Opens based on the exact failure reason and replies in English, Hinglish, Hindi script, or Tamil.
* **Structured Recovery Flows:**
  * *Reschedule:* Collects a valid date (**today to +3 days IST, no Sundays**) and slot (**morning, afternoon, or evening**), confirms it back to the buyer, then updates the TMS.
  * *Address Fix:* Collects **house number, landmark, and pincode**, checks pincode serviceability before writing back, and updates the address.
  * *Cash Not Ready:* Offers a switch to **prepaid** (the TMS handles sending the payment link).
  * *"Not Ordered" or Refusal:* Politely checks if a family member placed the order; if the buyer still refuses, confirms politely and marks RTO without arguing.
  * *Silence and Abuse:* Sends **at most 1 reminder**, then hands off to the Gurugram desk; closes politely on abusive messages.
* **Code-Level Safety Controls:** Masks PII (phone numbers, names, addresses) in Go before LLM calls and logs, intercepts `STOP` before the LLM runs to opt the buyer out and lock the thread, and blocks promises of refunds, discounts, or free delivery.
* **Ops Console:** Live filterable NDR list, full conversation view with a per-shipment event timeline, **Human Takeover** (pauses automated replies), and live pilot metrics.
* **Backend Brand Configuration:** Backend configuration model supporting per-brand tone, allowed actions, and languages.
* **Local CLI Eval Harness:** In-memory CLI tool that replays the 300 sample conversations to check outcome accuracy and estimate ₹ cost per rescued shipment.

### Out of Scope (Post-Pilot Roadmap)
* **Live WhatsApp Business API and Meta Template Approvals:** Longer than the 5-day window; channel logic is kept behind an interface so WhatsApp or Twilio can be plugged in after the pilot.
* **Outbound Voice Calling:** Deferred past the initial pilot to keep focus on chat reliability, idempotent TMS writes, and ops takeover.
* **Self-Serve Brand Config UI and Eval Dashboard:** Brand settings are modeled in the backend and evaluations run through the local CLI for the pilot; dedicated web screens for both are planned for the next phase.
* **Payment Processing, Refunds, Discounts, and Free Delivery:** Payment links stay owned by the TMS on prepaid switches, and commercial concessions remain off-limits.
* **TMS Modernization and Enterprise Auth/RBAC:** Shipped as a focused Go service with clean adapters rather than reworking Dellivery's internal TMS.

---

## 5. Risks and Mitigations

| Risk | Impact | Mitigation |
| :--- | :--- | :--- |
| **Dropped webhooks from TMS** | Missed 30-minute SLA and silent RTOs | Pair webhook ingestion with a paced backup poller (`status=open`, 50/page) deduplicated by `awb`. |
| **Dropped response on a succeeded write** | Double-booked re-attempt and courier penalties | Send a deterministic `Idempotency-Key` on writes; on timeout or `5xx`, verify current shipment state via `GET /v1/shipments/{awb}` before retrying. |
| **30 RPM cap exhaustion and `5xx` bursts** | Stalled write-backs or failed runs | Use a shared per-key token-bucket limiter in the TMS client, honor `Retry-After` on `429`, and apply jittered backoff on `5xx`. |
| **PII leaking into AI prompts or logs** | Compliance violation and pilot halt | Mask phone numbers, addresses, and names in Go before LLM requests and logs; keep raw values only for TMS writes and Ops Console views. |
| **Unauthorized promises or invalid slots** | Brand chargebacks or rejected TMS writes | Validate dates (no Sundays, within +3 days), slots (`morning`, `afternoon`, `evening`), and pincodes in code, and block refund/discount/free-delivery language. |
| **Ignored `STOP` or reminder spam** | Legal risk and customer frustration | Intercept `STOP` deterministically before the LLM runs and enforce a hard cap of 1 reminder before escalating to Fatima's desk. |
| **Fake reschedules inflating short-term metrics** | Next-run delivery success falls below 70% | Require explicit customer confirmation before writing to TMS and track actual next-attempt delivery rate across Weeks 1 to 4. |
