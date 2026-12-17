-- +goose Up
-- Bol accepts a new offer before its stock is live: asked "is it for
-- sale?" seconds after the create, Bol can answer "no stock left" for an
-- offer created with stock. So a new offer's for-sale check is not trusted
-- right away: for_sale_recheck_at is when to ask Bol again (NULL: nothing
-- pending). Until then the listing shows no not-for-sale note, and the
-- recheck_bol_for_sale job asks Bol and stores the answer.
--
-- The partial index serves that job's "which rechecks are due" lookup; it
-- holds only the few listings created in the last minutes.
ALTER TABLE product_channel_listings ADD COLUMN for_sale_recheck_at TIMESTAMPTZ;
CREATE INDEX product_channel_listings_for_sale_recheck_idx
    ON product_channel_listings (for_sale_recheck_at) WHERE for_sale_recheck_at IS NOT NULL;

INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES
    ('recheck_bol_for_sale', true, 5)
ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'recheck_bol_for_sale';
DROP INDEX IF EXISTS product_channel_listings_for_sale_recheck_idx;
ALTER TABLE product_channel_listings DROP COLUMN for_sale_recheck_at;
