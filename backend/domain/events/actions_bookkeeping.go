package events

// VAT codes and the chart of accounts (backend/application/bookkeeping).
var (
	VATCodesSeeded = defineAction("bookkeeping.vat_codes.seeded",
		"A shop got its country's VAT codes when Invoices was turned on; entity_id is the tenant (data: country, count).")
	ChartSetUp = defineAction("bookkeeping.chart.set_up",
		"A shop set up its chart of accounts; entity_id is the tenant (data: scheme, empty for none; sections chosen; accounts created).")
)
