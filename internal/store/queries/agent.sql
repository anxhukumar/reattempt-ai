-- name: ListShipmentsFiltered :many
SELECT * FROM shipments
WHERE (sqlc.narg('ndr_status')::text IS NULL OR ndr_status = sqlc.narg('ndr_status'))
  AND (sqlc.narg('reason_code')::text IS NULL OR reason_code = sqlc.narg('reason_code'))
  AND (sqlc.narg('brand')::text IS NULL OR brand = sqlc.narg('brand'))
  AND (
      sqlc.narg('search')::text IS NULL
      OR awb ILIKE '%' || sqlc.narg('search') || '%'
      OR customer_name ILIKE '%' || sqlc.narg('search') || '%'
      OR brand ILIKE '%' || sqlc.narg('search') || '%'
      OR address_city ILIKE '%' || sqlc.narg('search') || '%'
      OR address_pincode ILIKE '%' || sqlc.narg('search') || '%'
  )
ORDER BY updated_at DESC, attempted_at DESC
LIMIT $1 OFFSET $2;

-- name: UpdateShipmentLifecycle :one
UPDATE shipments
SET ndr_status        = $2,
    resolution_action = COALESCE($3, resolution_action),
    opted_out         = CASE WHEN $4::boolean THEN TRUE ELSE opted_out END,
    human_takeover    = CASE WHEN $5::boolean THEN TRUE ELSE human_takeover END,
    resolved_at       = CASE WHEN $2 IN ('resolved', 'rto', 'opted_out') THEN COALESCE(resolved_at, NOW()) ELSE resolved_at END,
    updated_at        = NOW()
WHERE awb = $1
RETURNING *;

-- name: UpdateShipmentAddress :one
UPDATE shipments
SET address_line1    = $2,
    address_landmark = $3,
    address_city     = $4,
    address_pincode  = $5,
    updated_at       = NOW()
WHERE awb = $1
RETURNING *;

-- name: UpdateShipmentPaymentMode :one
UPDATE shipments
SET payment_mode = $2,
    updated_at   = NOW()
WHERE awb = $1
RETURNING *;

-- name: SetShipmentHumanTakeover :one
UPDATE shipments
SET human_takeover = $2,
    updated_at     = NOW()
WHERE awb = $1
RETURNING *;

-- name: IncrementShipmentReminder :one
UPDATE shipments
SET reminder_count   = reminder_count + 1,
    last_reminded_at = NOW(),
    updated_at       = NOW()
WHERE awb = $1
RETURNING *;

-- name: UpsertConversation :one
INSERT INTO conversations (
    id,
    awb,
    language,
    status,
    tms_api_key_enc,
    is_eval
) VALUES (
    $1, $2, $3, 'active', $4, $5
)
ON CONFLICT (awb) DO UPDATE SET
    language        = EXCLUDED.language,
    tms_api_key_enc = COALESCE(EXCLUDED.tms_api_key_enc, conversations.tms_api_key_enc),
    is_eval         = EXCLUDED.is_eval,
    updated_at      = NOW()
RETURNING *;

-- name: GetConversationByID :one
SELECT * FROM conversations
WHERE id = $1;

-- name: GetConversationByAWB :one
SELECT * FROM conversations
WHERE awb = $1;

-- name: UpdateConversationState :one
UPDATE conversations
SET language        = $2,
    status          = $3,
    pending_action  = $4,
    last_outcome    = COALESCE($5, last_outcome),
    total_cost_inr  = total_cost_inr + $6,
    unit_tokens_enc = $7,
    updated_at      = NOW()
WHERE id = $1
RETURNING *;

-- name: InsertMessage :one
INSERT INTO messages (
    conversation_id,
    awb,
    sender,
    content_masked,
    content_raw,
    input_tokens,
    output_tokens,
    cost_inr
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
RETURNING *;

-- name: ListMessagesByConversation :many
SELECT * FROM messages
WHERE conversation_id = $1
ORDER BY id ASC;

-- name: ListTimelineByAWB :many
SELECT * FROM timeline_events
WHERE awb = $1
ORDER BY created_at DESC, id DESC
LIMIT 100;

-- name: GetTMSWriteByKey :one
SELECT * FROM tms_write_ledger
WHERE idempotency_key = $1;

-- name: InsertTMSWritePending :exec
INSERT INTO tms_write_ledger (
    idempotency_key,
    awb,
    action,
    request_payload,
    status
) VALUES (
    $1, $2, $3, $4, 'pending'
)
ON CONFLICT (idempotency_key) DO NOTHING;

-- name: UpdateTMSWriteResult :exec
UPDATE tms_write_ledger
SET status        = $2,
    http_status   = $3,
    response_body = $4,
    updated_at    = NOW()
WHERE idempotency_key = $1;

-- name: GetKPIStats :one
SELECT
    COUNT(*) FILTER (WHERE ndr_status = 'open')::bigint      AS open_count,
    COUNT(*) FILTER (WHERE ndr_status = 'resolved')::bigint  AS resolved_count,
    COUNT(*) FILTER (WHERE ndr_status = 'rto')::bigint       AS rto_count,
    COUNT(*) FILTER (WHERE ndr_status = 'escalated')::bigint AS escalated_count,
    COUNT(*) FILTER (WHERE ndr_status = 'opted_out')::bigint AS opted_out_count,
    COALESCE((SELECT SUM(total_cost_inr) FROM conversations WHERE is_eval = FALSE), 0)::double precision AS total_cost_inr
FROM shipments;

-- name: DeleteConversationByAWB :exec
DELETE FROM conversations WHERE awb = $1;

-- name: DeleteTMSLedgerByAWB :exec
DELETE FROM tms_write_ledger WHERE awb = $1;

-- name: DeleteNonIngestTimelineByAWB :exec
DELETE FROM timeline_events WHERE awb = $1 AND event_type <> 'ndr.ingested';

-- name: ResetShipmentStateByAWB :exec
UPDATE shipments
SET ndr_status        = 'open',
    resolution_action = NULL,
    opted_out         = FALSE,
    human_takeover    = FALSE,
    reminder_count    = 0,
    last_reminded_at  = NULL,
    resolved_at       = NULL,
    updated_at        = NOW()
WHERE awb = $1;

-- name: DeleteAllConversations :exec
DELETE FROM conversations;

-- name: DeleteAllTMSLedger :exec
DELETE FROM tms_write_ledger;

-- name: DeleteAllNonIngestTimeline :exec
DELETE FROM timeline_events WHERE event_type <> 'ndr.ingested';

-- name: ResetAllShipmentStates :exec
UPDATE shipments
SET ndr_status        = 'open',
    resolution_action = NULL,
    opted_out         = FALSE,
    human_takeover    = FALSE,
    reminder_count    = 0,
    last_reminded_at  = NULL,
    resolved_at       = NULL,
    updated_at        = NOW();

-- name: GetBrandConfig :one
SELECT * FROM brand_configs WHERE brand = $1;

-- name: ListBrandConfigs :many
WITH all_brands AS (
    SELECT DISTINCT brand FROM shipments
    UNION
    SELECT brand FROM brand_configs
)
SELECT
    ab.brand,
    COALESCE(bc.allow_prepaid_switch, TRUE)::boolean AS allow_prepaid_switch,
    COALESCE(bc.max_reattempt_days, 3)::int          AS max_reattempt_days,
    COALESCE(bc.support_contact, 'Gurugram NDR Desk')::text AS support_contact,
    COALESCE(bc.custom_tone, 'polite, concise, helpful')::text AS custom_tone,
    COALESCE(bc.updated_at, NOW())::timestamptz      AS updated_at
FROM all_brands ab
LEFT JOIN brand_configs bc ON bc.brand = ab.brand
ORDER BY ab.brand ASC;

-- name: UpsertBrandConfig :one
INSERT INTO brand_configs (
    brand,
    allow_prepaid_switch,
    max_reattempt_days,
    support_contact,
    custom_tone,
    updated_at
) VALUES (
    $1, $2, $3, $4, $5, NOW()
)
ON CONFLICT (brand) DO UPDATE SET
    allow_prepaid_switch = EXCLUDED.allow_prepaid_switch,
    max_reattempt_days   = EXCLUDED.max_reattempt_days,
    support_contact      = EXCLUDED.support_contact,
    custom_tone          = EXCLUDED.custom_tone,
    updated_at           = NOW()
RETURNING *;
