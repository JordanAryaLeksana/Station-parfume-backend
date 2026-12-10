-- +goose Up
ALTER TABLE products ADD COLUMN texts_edited_at TIMESTAMPTZ;

-- +goose Down
ALTER TABLE products DROP COLUMN texts_edited_at;
