-- +goose Up
-- #379: the WhatsApp assistant (the bot that answers customers' messages)
-- is off unless the shop switches it on, for new and for existing
-- connections: a shop's number is usually the one customers write to a
-- person on. A number's confirmation link and STOP still answer.
ALTER TABLE integration_connections
    ADD COLUMN whatsapp_assistant_enabled BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE integration_connections DROP COLUMN whatsapp_assistant_enabled;
