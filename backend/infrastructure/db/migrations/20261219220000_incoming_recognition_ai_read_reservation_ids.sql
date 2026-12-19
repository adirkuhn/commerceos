-- +goose Up

-- Each AI read a reader took before asking the AI connection, as
-- [{"id": ..., "at": ...}] (domain/incoming.Recognition.ReserveAIRead):
-- a reader ends only its own reservation, and only those older than
-- incoming.AIReadReservationTimeout are given back (#232). The count and
-- newest time kept so far (ai_reads_reserved, ai_read_reserved_at) are no
-- longer used; their reservations move here.
ALTER TABLE incoming_recognitions ADD COLUMN ai_read_reservations JSONB NOT NULL DEFAULT '[]';

UPDATE incoming_recognitions r
   SET ai_read_reservations = x.list, ai_reads_reserved = 0, ai_read_reserved_at = NULL
  FROM (SELECT document_id,
               jsonb_agg(jsonb_build_object('id', gen_random_uuid(), 'at', COALESCE(ai_read_reserved_at, now()))) AS list
          FROM incoming_recognitions, generate_series(1, ai_reads_reserved)
         WHERE ai_reads_reserved > 0
         GROUP BY document_id) x
 WHERE r.document_id = x.document_id;

-- +goose Down

ALTER TABLE incoming_recognitions DROP COLUMN ai_read_reservations;
