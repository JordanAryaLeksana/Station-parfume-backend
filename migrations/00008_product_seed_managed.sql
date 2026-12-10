-- +goose Up
ALTER TABLE products ADD COLUMN seed_managed BOOLEAN NOT NULL DEFAULT TRUE;

-- +goose Down
ALTER TABLE products DROP COLUMN seed_managed;
