-- +goose Up
ALTER TABLE products ADD COLUMN removed_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE products DROP COLUMN removed_at;
