-- +goose Up

-- The AI reads of a document (ai_reads) taken by readers still at work,
-- and when the newest was taken (domain/incoming.Recognition.ReserveAIRead):
-- a reader that crashed before recording its read never gives it back, so
-- reservations older than incoming.AIReadReservationTimeout are given
-- back by the next reading. NULL when none is reserved.
ALTER TABLE incoming_recognitions ADD COLUMN ai_reads_reserved INT NOT NULL DEFAULT 0;
ALTER TABLE incoming_recognitions ADD COLUMN ai_read_reserved_at TIMESTAMPTZ;

-- +goose Down

ALTER TABLE incoming_recognitions DROP COLUMN ai_read_reserved_at;
ALTER TABLE incoming_recognitions DROP COLUMN ai_reads_reserved;
