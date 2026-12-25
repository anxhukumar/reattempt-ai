-- +goose Up

ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS tms_api_key_enc BYTEA,
    ADD COLUMN IF NOT EXISTS pending_action  JSONB,
    ADD COLUMN IF NOT EXISTS last_outcome    TEXT,
    ADD COLUMN IF NOT EXISTS is_eval         BOOLEAN NOT NULL DEFAULT FALSE;    

CREATE INDEX IF NOT EXISTS idx_conversations_is_eval ON conversations (is_eval);

-- Per-brand guardrails & policy configuration.
CREATE TABLE brand_configs (
    brand                TEXT PRIMARY KEY,
    allow_prepaid_switch BOOLEAN NOT NULL DEFAULT TRUE,
    max_reattempt_days   INT NOT NULL DEFAULT 3,
    support_contact      TEXT NOT NULL DEFAULT 'Gurugram NDR Desk',
    custom_tone          TEXT NOT NULL DEFAULT 'polite, concise, helpful',
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- +goose Down
DROP TABLE IF EXISTS brand_configs;
ALTER TABLE conversations
    DROP COLUMN IF EXISTS is_eval,
    DROP COLUMN IF EXISTS last_outcome,
    DROP COLUMN IF EXISTS pending_action,
    DROP COLUMN IF EXISTS tms_api_key_enc;
