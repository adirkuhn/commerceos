package events

// VAT codes and the chart of accounts (backend/application/bookkeeping),
// and the journal (backend/application/journal). Journal data holds ids,
// kinds, dates, counts and amounts only, never a description.
var (
	VATCodesSeeded = defineAction("bookkeeping.vat_codes.seeded",
		"A shop got its country's VAT codes when Invoices was turned on; entity_id is the tenant (data: country, count).")
	VATCodeCreated = defineAction("bookkeeping.vat_code.created",
		"A shop added a sales VAT code of its own; entity_id is the code (data: rate_basis_points).")
	ChartSetUp = defineAction("bookkeeping.chart.set_up",
		"A shop set up its chart of accounts; entity_id is the tenant (data: scheme, empty for none; sections chosen; accounts created).")
	ChartConfirmed = defineAction("bookkeeping.chart.confirmed",
		"A shop checked which account each use books to and started bookkeeping on its chart: posting begins; entity_id is the tenant.")
	ChartReset = defineAction("bookkeeping.chart.reset",
		"A shop reset its chart of accounts to set it up again; the accounts and the entries posted from documents were removed; entity_id is the tenant (data: accounts, entries removed).")
	JournalEntryPosted = defineAction("bookkeeping.journal_entry.posted",
		"A journal entry was posted; entity_id is the entry (data: kind, entry_date, lines, total_minor_units; source_type when posted from a document).")
	JournalEntryReversed = defineAction("bookkeeping.journal_entry.reversed",
		"A journal entry was cancelled by a reversal; entity_id is the reversed entry (data: reversal_id, entry_date, kind of the reversed entry).")
	PostingFailed = defineAction("bookkeeping.posting.failed",
		"A document could not be posted to the journal and waits in the shop's list of posting problems; entity_id is the document (data: source_type, code, attempts).")
	FinancialYearClosed = defineAction("bookkeeping.financial_year.closed",
		"A shop closed a financial year: its result moved to the result account and nothing can be posted in it any more; entity_id is the year (data: start_date, end_date, result_minor_units; closing_entry_id when anything moved).")
	LegalFormChanged = defineAction("bookkeeping.legal_form.changed",
		"A shop set the legal form of its business (vof, eenmanszaak, bv or none), which decides whether its year result is split over partners; entity_id is the tenant (data: legal_form, previous).")
	PartnerCreated = defineAction("bookkeeping.partner.created",
		"A shop added a partner (owner) of its business, with their capital and private deposit and withdrawal accounts; entity_id is the partner (data: number, accounts_created).")
	PartnerUpdated = defineAction("bookkeeping.partner.updated",
		"A shop changed a partner's name or the days they joined or left; entity_id is the partner (changes: name, joined_on, left_on).")
	PartnerArchived = defineAction("bookkeeping.partner.archived",
		"A shop archived a partner: kept with their accounts and past years, no longer in new profit splits; entity_id is the partner.")
	ProfitSplitSet = defineAction("bookkeeping.profit_split.set",
		"A shop set how a financial year's result is split over its partners (labour fee, interest on capital, share of the rest); entity_id is the year (data: partners, share_basis_points per partner id).")
	IncomeTaxCorrectionsSet = defineAction("bookkeeping.income_tax_corrections.set",
		"A shop set a partner's fiscal corrections on their share of a financial year's profit, for their income-tax return; entity_id is the year (data: partner_id, corrections, total_minor).")
	IncomeTaxParamsSet = defineAction("bookkeeping.income_tax_params.set",
		"A shop set a financial year's own tax figures for the partners' deductions (zelfstandigenaftrek, startersaftrek, MKB-winstvrijstelling, KIA table), or went back to the app's; entity_id is the year (data: year, own).")
	IncomeTaxKIASet = defineAction("bookkeeping.income_tax_kia.set",
		"A shop set which assets bought in a financial year it leaves out of the small-scale investment deduction (KIA); entity_id is the year (data: excluded).")
	IncomeTaxPartnerYearSet = defineAction("bookkeeping.income_tax_partner_year.set",
		"A shop set what a partner says about a financial year for their deductions: the hours criterion met, a starter; entity_id is the year (data: partner_id, meets_hours, starter).")
	FinancialYearReopened = defineAction("bookkeeping.financial_year.reopened",
		"A shop's owner reopened its last closed financial year and its closing entry was reversed; entity_id is the year (data: start_date, end_date, reversed_entries).")
	VATFrequencyChanged = defineAction("bookkeeping.vat_frequency.changed",
		"A shop changed how often it files its VAT return and its open VAT periods were laid out again; entity_id is the tenant (data: frequency, previous).")
	FiscalYearStartChanged = defineAction("bookkeeping.fiscal_year_start.changed",
		"A shop changed the month its financial years start in and its open years were laid out again; closed years stay; entity_id is the tenant (data: start_month, previous).")
	BooksStartChanged = defineAction("bookkeeping.books_start.changed",
		"A shop's owner changed the day its books start: entries posted from documents dated before it were removed, and the documents from it on are posted; entity_id is the tenant (data: from and previous, absent for none; entries and vat_periods_filed_elsewhere removed).")
	LedgerRoleAssigned = defineAction("bookkeeping.ledger_role.assigned",
		"A shop gave one of the uses the books rely on (debtors, VAT to pay, stock, ...) to another ledger account; entity_id is the account (data: role, previous_account_id when it moved).")
	LedgerAccountCreated = defineAction("bookkeeping.ledger_account.created",
		"A shop added a ledger account of its own to its chart; entity_id is the account (data: code, type).")
	LedgerAccountUpdated = defineAction("bookkeeping.ledger_account.updated",
		"A shop changed a ledger account's number, name or type (the type only while it has no entries); entity_id is the account (data: fields changed).")
	LedgerAccountArchived = defineAction("bookkeeping.ledger_account.archived",
		"A shop archived a used ledger account: kept for its history and reports, no longer offered for new bookings; entity_id is the account.")
	LedgerAccountRestored = defineAction("bookkeeping.ledger_account.restored",
		"A shop took a ledger account out of the archive; entity_id is the account.")
	LedgerAccountDeleted = defineAction("bookkeeping.ledger_account.deleted",
		"A shop deleted a ledger account nothing referred to; entity_id is the account (data: code, type).")
	LedgerAccountMerged = defineAction("bookkeeping.ledger_account.merged",
		"A shop merged a ledger account listed as one account twice into the other, while nothing booked or issued named it: every rule, default, mapping, VAT code, bank account link, draft document, template and import link that named it names the kept account now, and it was deleted. entity_id is the account kept (changes: per kind of reference moved, e.g. bank_rules, the merged account's id before and the kept one's after; data: merged_id, merged_code, merged_name, moved: rows moved per kind).")
	PostingCatchUpRequested = defineAction("bookkeeping.posting.catch_up_requested",
		"The shop asked for the documents not posted yet, or changed since they were last looked at, to be posted -- every document when full; entity_id is the tenant (data: full).")
	VATReturnFiled = defineAction("bookkeeping.vat_return.filed",
		"A shop marked a VAT return filed and its period locked; entity_id is the VAT period (data: start_date, end_date, payable_euros).")
	VATReturnFiledElsewhere = defineAction("bookkeeping.vat_return.filed_elsewhere",
		"A shop's owner said a VAT return was filed outside CommerceOS (before the shop moved here); the period is locked like a filed one; entity_id is the VAT period (data: start_date, end_date).")
	VATCorrectionFiled = defineAction("bookkeeping.vat_correction.filed",
		"A shop filed a correction (suppletie) of a filed VAT period; its entries leave the open return; entity_id is the correction (data: vat_period_id, entries, payable_euros).")
	OSSReturnFiled = defineAction("bookkeeping.oss_return.filed",
		"A shop marked a quarter's OSS return filed; entity_id is the tenant (data: start_date, end_date, countries, vat_minor_units).")
	OSSSettingsChanged = defineAction("bookkeeping.oss.settings_changed",
		"A shop turned its one-stop-shop registration on or off, or changed an EU country's VAT rate; entity_id is the tenant (data: registered; or country, rate_basis_points).")
	StockBooksChanged = defineAction("bookkeeping.stock_books.changed",
		"A shop started or stopped keeping its stock value in the books; its stock days are posted again; entity_id is the tenant (data: enabled, from, accounts_created).")
	StockOpeningPosted = defineAction("bookkeeping.stock_opening.posted",
		"A shop posted the value of its stock on hand when it started keeping stock in the books; entity_id is the journal entry (data: date, value_minor_units, skus).")
	AuditFileExported = defineAction("bookkeeping.auditfile.exported",
		"A shop downloaded a financial year as an XAF audit file; entity_id is the financial year (data: start_date, end_date, entries).")
)
