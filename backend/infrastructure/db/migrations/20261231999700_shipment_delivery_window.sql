-- +goose Up
-- #387: when the carrier expects to deliver a parcel (MyParcel's
-- delivery_moment): start, end, how sure it is (expected/estimated) and
-- the delivery address's time zone the times are told in. NULL: none
-- known. A later status without a window keeps the last one.
ALTER TABLE shipments
    ADD COLUMN delivery_window_start    TIMESTAMPTZ NULL,
    ADD COLUMN delivery_window_end      TIMESTAMPTZ NULL,
    ADD COLUMN delivery_window_type     TEXT        NULL,
    ADD COLUMN delivery_window_timezone TEXT        NULL;

-- +goose Down
ALTER TABLE shipments
    DROP COLUMN delivery_window_start,
    DROP COLUMN delivery_window_end,
    DROP COLUMN delivery_window_type,
    DROP COLUMN delivery_window_timezone;
