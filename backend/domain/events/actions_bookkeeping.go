package events

// VAT codes and the chart of accounts (backend/application/bookkeeping).
var (
	VATCodesSeeded = defineAction("bookkeeping.vat_codes.seeded",
		"A shop got its country's VAT codes when Invoices was turned on; entity_id is the tenant (data: country, count).")
	VATCodeCreated = defineAction("bookkeeping.vat_code.created",
		"A shop added a sales VAT code of its own; entity_id is the code (data: rate_basis_points).")
	ChartSetUp = defineAction("bookkeeping.chart.set_up",
		"A shop set up its chart of accounts; entity_id is the tenant (data: scheme, empty for none; sections chosen; accounts created).")
)
