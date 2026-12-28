-- +goose Up
-- The balance types a bank last gave when none of them was booked (#328),
-- comma separated: the shop is told why there is no balance check. NULL
-- once it gives a booked balance.
ALTER TABLE bank_connection_accounts ADD COLUMN reported_balance_types TEXT;

-- +goose Down
ALTER TABLE bank_connection_accounts DROP COLUMN reported_balance_types;
