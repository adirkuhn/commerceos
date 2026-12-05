-- +goose Up

-- A shop's exchange rates by day (domain/fx), replacing fx_rates, which
-- kept one undated rate per currency. A rate says what 1 unit of
-- base_currency (the shop's currency when the rate was saved) was worth in
-- currency_code on rate_date, in millionths (EUR->USD at 1.0876 is
-- 1087600): six decimals keep every ECB rate whole, where basis points
-- lost the fifth. A rate is typed in by hand (manual) or taken from the
-- European Central Bank's reference rates (ecb); on a day with both, the
-- hand-typed one counts. base_currency is kept on the row because the
-- shop can change its currency later: rates against the old one then
-- stop applying instead of being read against the new one.
-- commerceos_app gets its grants from 020's ALTER DEFAULT PRIVILEGES.
CREATE TABLE exchange_rates_daily (
    id            UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     UUID        NOT NULL,
    rate_date     DATE        NOT NULL,
    base_currency CHAR(3)     NOT NULL CHECK (base_currency ~ '^[A-Z]{3}$'),
    currency_code CHAR(3)     NOT NULL CHECK (currency_code ~ '^[A-Z]{3}$'),
    rate_micros   BIGINT      NOT NULL CHECK (rate_micros > 0 AND rate_micros <= 10000000000000),
    source        TEXT        NOT NULL CHECK (source IN ('manual', 'ecb')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (currency_code <> base_currency),
    UNIQUE (tenant_id, base_currency, currency_code, rate_date, source)
);

-- "The latest rate on or before a date" walks this index backwards.
CREATE INDEX exchange_rates_daily_lookup_idx
    ON exchange_rates_daily (tenant_id, base_currency, currency_code, rate_date DESC);

ALTER TABLE exchange_rates_daily ENABLE ROW LEVEL SECURITY;
ALTER TABLE exchange_rates_daily FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON exchange_rates_daily
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Every rate kept so far becomes a hand-typed rate from the day it was
-- last changed, against the shop's currency (basis points x 100).
INSERT INTO exchange_rates_daily (tenant_id, rate_date, base_currency, currency_code, rate_micros, source, created_at, updated_at)
SELECT r.tenant_id, (r.updated_at AT TIME ZONE 'UTC')::date, s.default_currency, r.currency_code,
       r.rate_basis_points * 100, 'manual', r.created_at, r.updated_at
FROM fx_rates r
JOIN tenant_settings s ON s.tenant_id = r.tenant_id
WHERE r.currency_code <> s.default_currency;

DROP TABLE fx_rates;

-- A shop's exchange-rate set-up: whether it takes the ECB rates. Off
-- until switched on in Settings > Exchange rates. When the ECB rates were
-- last taken is read from the rates themselves.
CREATE TABLE fx_settings (
    tenant_id   UUID        PRIMARY KEY,
    ecb_enabled BOOLEAN     NOT NULL DEFAULT FALSE,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE fx_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE fx_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fx_settings
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- Takes the ECB rates every hour; it only downloads after 16:00 in
-- Frankfurt on a working day, once the day's rates are out, and right away
-- for a shop that has none yet.
INSERT INTO scheduled_jobs (job_key, enabled, interval_minutes) VALUES ('ecb_rates', TRUE, 60)
    ON CONFLICT (job_key) DO NOTHING;

-- +goose Down
DELETE FROM scheduled_jobs WHERE job_key = 'ecb_rates';
DROP TABLE fx_settings;

CREATE TABLE fx_rates (
    id                UUID        PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id         UUID        NOT NULL,
    currency_code     CHAR(3)     NOT NULL,
    rate_basis_points BIGINT      NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fx_rates_rate_positive_check CHECK (rate_basis_points > 0),
    CONSTRAINT fx_rates_tenant_currency_unique UNIQUE (tenant_id, currency_code)
);
CREATE INDEX fx_rates_tenant_id_idx ON fx_rates (tenant_id);
ALTER TABLE fx_rates ENABLE ROW LEVEL SECURITY;
ALTER TABLE fx_rates FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON fx_rates
    USING (current_setting('app.current_tenant', true) = 'bypass_rls'
        OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid);

-- The latest hand-typed rate per currency goes back (rounded to basis points).
INSERT INTO fx_rates (tenant_id, currency_code, rate_basis_points, created_at, updated_at)
SELECT DISTINCT ON (tenant_id, currency_code) tenant_id, currency_code,
       GREATEST(1, (rate_micros + 50) / 100), created_at, updated_at
FROM exchange_rates_daily
WHERE source = 'manual'
ORDER BY tenant_id, currency_code, rate_date DESC;

DROP TABLE exchange_rates_daily;
