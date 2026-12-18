-- +goose Up

-- How many times a document was sent to the shop's AI connection
-- (domain/incoming.Recognition.AIReads): reading it again stops asking at
-- incoming.MaxAIReads. Not derivable from events: an ask that failed
-- still counts.
ALTER TABLE incoming_recognitions ADD COLUMN ai_reads INT NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE incoming_recognitions DROP COLUMN ai_reads;
