-- +goose Up

-- A substitute or extra item staff chose to ship without when completing
-- a picking or packing session (no stock, "ship without") was marked
-- replayed like one that was sent, so a finished session showed the line
-- as replaced (#297). shipped_without keeps that nothing replaced the line
-- and nothing was added. It is set together with replayed_at. A constant
-- default adds the column without rewriting the table; the previous
-- release never reads it.
ALTER TABLE pack_scans ADD COLUMN shipped_without BOOLEAN NOT NULL DEFAULT false;
ALTER TABLE pick_scans ADD COLUMN shipped_without BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE pick_scans DROP COLUMN shipped_without;
ALTER TABLE pack_scans DROP COLUMN shipped_without;
