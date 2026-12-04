package events

// Fixed assets (backend/application/assets). Data never names the asset:
// ids, amounts, dates and counts only.
var (
	AssetCreated = defineAction("bookkeeping.fixed_asset.created",
		"A fixed asset was added; entity_id is the asset (data: cost_minor, residual_minor, life_months, purchase_date, start_month, from_purchase_line, incoming_document_id when made from a purchase line).")
	AssetUpdated = defineAction("bookkeeping.fixed_asset.updated",
		"A fixed asset was changed; entity_id is the asset (data as bookkeeping.fixed_asset.created). The books post its months again.")
	AssetDeleted = defineAction("bookkeeping.fixed_asset.deleted",
		"A fixed asset was deleted; entity_id is the asset. The books reverse what it posted.")
	AssetDisposed = defineAction("bookkeeping.fixed_asset.disposed",
		"A fixed asset was sold or scrapped; entity_id is the asset (data: disposed_on, proceeds_minor, result_minor -- the gain, or the loss below zero).")
	AssetRestored = defineAction("bookkeeping.fixed_asset.restored",
		"A fixed asset's disposal was undone: the shop has it again; entity_id is the asset.")
	AssetAccountsSetUp = defineAction("bookkeeping.fixed_asset_accounts.set_up",
		"The shop's fixed asset ledger accounts were set up; entity_id is the tenant (data: assigned, created).")
)
