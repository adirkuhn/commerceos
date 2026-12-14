-- +goose Up

-- A reading's lines that differ from a draft's and that the reader may
-- not replace, kept until the user chooses which to keep
-- (domain/incoming.LineChoice): the lines, their origins, whether their
-- prices include VAT and the reading's marks for them. NULL when there is
-- nothing to choose. A line's self-assessed VAT is read from its code.
ALTER TABLE incoming_recognitions ADD COLUMN line_choice JSONB;

-- +goose Down

ALTER TABLE incoming_recognitions DROP COLUMN line_choice;
