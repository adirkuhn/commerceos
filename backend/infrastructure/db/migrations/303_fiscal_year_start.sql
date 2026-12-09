-- +goose Up
-- The month a shop's financial years start in: 1 (January, calendar
-- years) until it picks another. Closed years keep their days; only the
-- open years after them are laid out again from the new month.
ALTER TABLE bookkeeping_settings
    ADD COLUMN fiscal_year_start_month SMALLINT NOT NULL DEFAULT 1
        CHECK (fiscal_year_start_month BETWEEN 1 AND 12);

-- +goose Down
ALTER TABLE bookkeeping_settings DROP COLUMN fiscal_year_start_month;
