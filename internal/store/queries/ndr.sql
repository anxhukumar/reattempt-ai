-- name: UpsertShipmentFromNDR :one
-- Inserts a new shipment or updates it only when the incoming NDR attempt
-- is at least as recent as what we already have, preserving local ops flags.
INSERT INTO shipments (
    awb,
    latest_ndr_id,
    brand,
    reason_code,
    courier_remark,
    attempt_no,
    attempted_at,
    payment_mode,
    cod_amount,
    customer_name,
    customer_phone,
    preferred_language,
    address_line1,
    address_city,
    address_pincode,
    items
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16
)
ON CONFLICT (awb) DO UPDATE SET
    latest_ndr_id      = CASE WHEN EXCLUDED.attempt_no >= shipments.attempt_no THEN EXCLUDED.latest_ndr_id ELSE shipments.latest_ndr_id END,
    reason_code        = CASE WHEN EXCLUDED.attempt_no >= shipments.attempt_no THEN EXCLUDED.reason_code ELSE shipments.reason_code END,
    courier_remark     = CASE WHEN EXCLUDED.attempt_no >= shipments.attempt_no THEN EXCLUDED.courier_remark ELSE shipments.courier_remark END,
    attempt_no         = GREATEST(shipments.attempt_no, EXCLUDED.attempt_no),
    attempted_at       = GREATEST(shipments.attempted_at, EXCLUDED.attempted_at),
    preferred_language = COALESCE(shipments.preferred_language, EXCLUDED.preferred_language),
    updated_at         = NOW()
RETURNING *;

-- name: InsertNDREventIfNew :one
-- Deduplicates by ndr_id. Returns pgx.ErrNoRows if this ndr_id was already ingested.
INSERT INTO ndr_events (
    ndr_id,
    awb,
    reason_code,
    courier_remark,
    attempt_no,
    attempted_at,
    source,
    raw_payload
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8
)
ON CONFLICT (ndr_id) DO NOTHING
RETURNING ndr_id;

-- name: InsertTimelineEvent :exec
INSERT INTO timeline_events (
    awb,
    event_type,
    actor,
    summary,
    metadata
) VALUES (
    $1, $2, $3, $4, $5
);

-- name: GetShipmentByAWB :one
SELECT * FROM shipments
WHERE awb = $1;

-- name: ListShipments :many
SELECT * FROM shipments
WHERE (sqlc.narg('ndr_status')::text IS NULL OR ndr_status = sqlc.narg('ndr_status'))
  AND (sqlc.narg('reason_code')::text IS NULL OR reason_code = sqlc.narg('reason_code'))
ORDER BY attempted_at DESC
LIMIT $1 OFFSET $2;