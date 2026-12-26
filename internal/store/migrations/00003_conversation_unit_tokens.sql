-- +goose Up
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS unit_tokens_enc BYTEA;

-- +goose Down
ALTER TABLE conversations
    DROP COLUMN IF EXISTS unit_tokens_enc;