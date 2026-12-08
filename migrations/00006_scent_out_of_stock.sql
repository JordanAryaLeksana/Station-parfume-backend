-- +goose Up
ALTER TABLE scents ADD COLUMN out_of_stock BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE scents DROP COLUMN out_of_stock;
