-- +goose Up

-- How each quote went (or goes) to its customer: emailed, or marked as
-- sent by the shop itself (domain/docsend). An email planned for later
-- keeps whom it goes to and its words until it is sent or cancelled, then
-- forgets them; what was sent is the quote's own, so nothing else is
-- copied. Whether a quote was sent is read from here (its latest sent_at).
CREATE TABLE quote_sends (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID        NOT NULL,
    quote_id      UUID        NOT NULL REFERENCES quotes(id) ON DELETE CASCADE,
    method        TEXT        NOT NULL CHECK (method IN ('email', 'manual')),
    recipients    TEXT[],
    subject       TEXT,
    body          TEXT,
    scheduled_for TIMESTAMPTZ,
    sent_at       TIMESTAMPTZ,
    cancelled_at  TIMESTAMPTZ,
    created_by    TEXT        NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Either sent, cancelled or still planned; only a planned email keeps
    -- its email, and only an email is planned.
    CONSTRAINT quote_sends_state CHECK (num_nonnulls(sent_at, cancelled_at) <= 1
        AND (sent_at IS NOT NULL OR scheduled_for IS NOT NULL)),
    CONSTRAINT quote_sends_email_kept CHECK ((recipients IS NOT NULL OR subject IS NOT NULL OR body IS NOT NULL)
        = (scheduled_for IS NOT NULL AND sent_at IS NULL AND cancelled_at IS NULL)),
    CONSTRAINT quote_sends_manual CHECK (method = 'email' OR scheduled_for IS NULL)
);
CREATE INDEX quote_sends_quote_idx ON quote_sends (quote_id, created_at);
CREATE INDEX quote_sends_waiting_idx ON quote_sends (scheduled_for)
    WHERE sent_at IS NULL AND cancelled_at IS NULL;
ALTER TABLE quote_sends ENABLE ROW LEVEL SECURITY;
ALTER TABLE quote_sends FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON quote_sends
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Every five minutes: send the quotes and order confirmations whose
-- planned time has come.
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('document_scheduled_sends', TRUE, 5)
ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'document_scheduled_sends';
DROP TABLE quote_sends;
