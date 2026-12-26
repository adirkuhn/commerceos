-- +goose Up

-- Paying refunds back through the sales channel or payment provider
-- (#295, part 2). A refund is saved with the order change that made it; a
-- background job (refund_dispatch) asks its route to pay it and records
-- the outcome here. state keeps saying whether the customer is owed the
-- amount (open, paid, and now dismissed: not needed); dispatch_state is
-- the finer state staff work from:
--   pending             waiting to be sent, or being sent
--   paid_automatically  the route confirmed it (channel_refund_reference)
--   by_hand             the order has no automatic route
--   failed              the route refused (last_error says why)
--   check_by_hand       unclear whether the route paid; check_outcome says
--                       what the last read of the route found
--   paid_by_hand        staff marked it paid
--   not_needed          staff dismissed it (dispatch_note says why)
--
-- route is the route's key ('' when the order has none). attempts counts
-- sends, retries the times staff chose "Try again" (the idempotency key
-- changes with it). claim_token / claimed_until hold a refund for one
-- worker while it is sent; not_before is when the job may take it again.
-- ignored_channel_refunds are route refunds staff confirmed are not this
-- one.
--
-- The previous release keeps writing state open/paid and never these
-- columns: the defaults make every refund it records "check by hand,
-- never sent" -- never sent by itself -- and code reads a refund paid
-- with another dispatch_state as paid by hand. Constant defaults add the
-- columns without rewriting the table; the checks are added NOT VALID
-- (validated by the next migration), so they do not scan it under this
-- lock.
ALTER TABLE sales_order_refunds
    ADD COLUMN route                      TEXT        NOT NULL DEFAULT '',
    ADD COLUMN dispatch_state             TEXT        NOT NULL DEFAULT 'check_by_hand',
    ADD COLUMN attempts                   INTEGER     NOT NULL DEFAULT 0,
    ADD COLUMN retries                    INTEGER     NOT NULL DEFAULT 0,
    ADD COLUMN last_error                 TEXT        NOT NULL DEFAULT '',
    ADD COLUMN last_attempt_at            TIMESTAMPTZ,
    ADD COLUMN last_checked_at            TIMESTAMPTZ,
    ADD COLUMN check_outcome              TEXT        NOT NULL DEFAULT 'never_sent',
    ADD COLUMN channel_refund_reference   TEXT        NOT NULL DEFAULT '',
    ADD COLUMN channel_amount_minor_units BIGINT,
    ADD COLUMN ignored_channel_refunds    TEXT[]      NOT NULL DEFAULT '{}',
    ADD COLUMN claim_token                TEXT        NOT NULL DEFAULT '',
    ADD COLUMN claimed_until              TIMESTAMPTZ,
    ADD COLUMN not_before                 TIMESTAMPTZ,
    ADD COLUMN dispatch_note              TEXT        NOT NULL DEFAULT '';

ALTER TABLE sales_order_refunds DROP CONSTRAINT sales_order_refunds_state_check;
ALTER TABLE sales_order_refunds
    ADD CONSTRAINT sales_order_refunds_state_check CHECK (state IN ('open', 'paid', 'dismissed')) NOT VALID,
    ADD CONSTRAINT sales_order_refunds_dispatch_state_check CHECK (dispatch_state IN
        ('pending', 'paid_automatically', 'by_hand', 'failed', 'check_by_hand', 'paid_by_hand', 'not_needed')) NOT VALID,
    ADD CONSTRAINT sales_order_refunds_check_outcome_check CHECK (check_outcome IN
        ('', 'unclear', 'unreachable', 'candidate', 'too_soon', 'amount_differs', 'not_paid', 'none_found', 'never_sent')) NOT VALID,
    ADD CONSTRAINT sales_order_refunds_dispatch_lengths_check CHECK (
        char_length(route) <= 100 AND char_length(last_error) <= 2000 AND char_length(channel_refund_reference) <= 200
        AND char_length(dispatch_note) <= 500 AND char_length(claim_token) <= 100 AND attempts >= 0 AND retries >= 0) NOT VALID;

-- Refunds recorded before: those paid were paid by hand (or by the
-- provider at once, which cannot be told apart now); the open ones stay
-- "check by hand, never sent": staff may have paid them already.
UPDATE sales_order_refunds SET dispatch_state = 'paid_by_hand', check_outcome = '' WHERE state = 'paid';

INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES
    ('refund_dispatch', true, 1)
ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'refund_dispatch';
UPDATE sales_order_refunds SET state = 'open' WHERE state = 'dismissed';
ALTER TABLE sales_order_refunds DROP CONSTRAINT sales_order_refunds_state_check;
ALTER TABLE sales_order_refunds ADD CONSTRAINT sales_order_refunds_state_check CHECK (state IN ('open', 'paid'));
ALTER TABLE sales_order_refunds
    DROP COLUMN route,
    DROP COLUMN dispatch_state,
    DROP COLUMN attempts,
    DROP COLUMN retries,
    DROP COLUMN last_error,
    DROP COLUMN last_attempt_at,
    DROP COLUMN last_checked_at,
    DROP COLUMN check_outcome,
    DROP COLUMN channel_refund_reference,
    DROP COLUMN channel_amount_minor_units,
    DROP COLUMN ignored_channel_refunds,
    DROP COLUMN claim_token,
    DROP COLUMN claimed_until,
    DROP COLUMN not_before,
    DROP COLUMN dispatch_note;
