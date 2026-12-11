-- +goose Up

-- What read each filled-in field and line of an incoming document and why
-- the value was taken (domain/incoming.Origin, LineOrigin), next to the
-- marks. Empty for readings from before this column.
ALTER TABLE incoming_recognitions ADD COLUMN origins JSONB NOT NULL DEFAULT '{}';

-- +goose Down

ALTER TABLE incoming_recognitions DROP COLUMN origins;
