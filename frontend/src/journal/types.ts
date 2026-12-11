import type { LedgerRole } from '../bookkeeping/types'

export const ENTRY_KINDS = ['manual', 'opening', 'auto', 'reversal', 'closing'] as const
export type EntryKind = typeof ENTRY_KINDS[number]

export interface JournalLine {
  id: string
  position: number
  ledger_account_id: string
  debit_minor: number
  credit_minor: number
  description: string
  vat_code_id?: string | null
  customer_id?: string | null
  supplier_id?: string | null
  /** The name of that customer or supplier now; absent when it was deleted. */
  party_name?: string
  // The document's or bank account's own currency when it is not the
  // shop's, and the line in it (positive a debit); null otherwise.
  foreign_currency?: string | null
  foreign_amount_minor?: number | null
}

export const POSTING_SOURCES = ['sales_invoice', 'incoming_document', 'invoice_payment', 'incoming_payment', 'bank_transaction', 'stock_day',
  'fixed_asset', 'asset_depreciation', 'asset_disposal', 'sales_order'] as const
export type PostingSourceType = typeof POSTING_SOURCES[number]

export interface JournalSource {
  type: PostingSourceType
  id: string
  version: number
  /** The invoice or incoming document of a payment, the financial account of a bank transaction. */
  parent_id?: string | null
}

export interface PostingStatus {
  /** The chart of accounts is set up: documents post. */
  ledger: boolean
  problems: number
}

export interface PostingProblem {
  id: string
  source_type: PostingSourceType
  source_id: string
  parent_id: string | null
  label: string
  code: string
  attempts: number
  first_seen_at: string
  last_seen_at: string
}

/** A VAT period an entry corrects. */
export interface VATPeriodRef {
  id: string
  start_date: string
  end_date: string
}

export interface JournalEntry {
  id: string
  kind: EntryKind
  entry_date: string
  /** The document's own date, when the entry was booked later because that date was locked. */
  document_date: string | null
  /** The filed VAT period the document date falls in: this entry corrects that return. */
  corrects_vat_period: VATPeriodRef | null
  description: string
  source: JournalSource | null
  reverses_entry_id: string | null
  reversed_by_entry_id: string | null
  total_minor: number
  created_at: string
  lines: JournalLine[]
}

export interface LineInput {
  ledger_account_id: string
  debit_minor: number
  credit_minor: number
  description: string
}

/** A line of the opening balance: what one customer owed, or one supplier was owed. */
export interface OpeningLineInput extends LineInput {
  customer_id?: string
  supplier_id?: string
}

export interface EntryInput {
  entry_date: string
  description: string
  lines: LineInput[]
}

export interface PageMeta {
  total: number
  page: number
  per_page: number
}

export interface EntryFilter {
  from?: string
  to?: string
  account_id?: string
  kind?: EntryKind | ''
  q?: string
  source_type?: PostingSourceType
  source_id?: string
  page?: number
  per_page?: number
}

export interface EntryPage {
  data: JournalEntry[]
  meta: PageMeta
}

export interface AccountLine {
  entry_id: string
  entry_kind: EntryKind
  entry_date: string
  entry_description: string
  description: string
  debit_minor: number
  credit_minor: number
  balance_minor: number
}

export interface AccountLines {
  opening_minor: number
  debit_minor: number
  credit_minor: number
  closing_minor: number
  lines: AccountLine[]
}

export interface AccountLinesPage {
  data: AccountLines
  meta: PageMeta
}

export interface TrialBalanceRow {
  ledger_account_id: string
  code: string
  name: string
  type: string
  opening_minor: number
  debit_minor: number
  credit_minor: number
  closing_minor: number
}

export interface TrialBalance {
  rows: TrialBalanceRow[]
  totals: { opening_minor: number; debit_minor: number; credit_minor: number; closing_minor: number }
}

export interface Period {
  from: string
  to: string
}

export const VAT_FREQUENCIES = ['month', 'quarter', 'year'] as const
export type VATFrequency = typeof VAT_FREQUENCIES[number]

/** How far the books are locked; every field is absent while nothing is. */
export interface PeriodLock {
  locked_until?: string
  years_locked_until?: string
  vat_locked_until?: string
  first_open_date?: string
  /** The day the books start, when the shop picked one: older documents are not booked. */
  books_from?: string
}

export interface FinancialYear {
  id: string
  start_date: string
  end_date: string
  status: 'open' | 'closed'
  closed_at?: string
  closed_by?: string
  closable: boolean
  reopenable: boolean
}

export interface VATPeriod {
  id: string
  start_date: string
  end_date: string
  frequency: VATFrequency
  status: 'open' | 'filed'
  filed_at?: string
}

export interface Periods {
  years: FinancialYear[]
  vat_periods: VATPeriod[]
  vat_frequency: VATFrequency
  /** The month (1 to 12) the financial years start in. */
  fiscal_year_start_month: number
  /** The day the shop picked for its books to start; absent when it picked none. */
  books_from?: string
  lock: PeriodLock
}

export const BOOKS_START_BLOCKERS = ['own_entries', 'year_closed', 'vat_filed', 'vat_split', 'later_locked', 'opening_balance'] as const
export type BooksStartBlocker = typeof BOOKS_START_BLOCKERS[number]

/** What starting the books on a day would remove, and why it cannot. */
export interface BooksStartPreview {
  from?: string
  previous?: string
  /** Entries posted from documents, and their reversals. */
  entries: number
  vat_periods_filed_elsewhere: number
  own_entries: number
  blockers: BooksStartBlocker[]
}

export interface ClosingLine {
  ledger_account_id: string
  code: string
  name: string
  /** Debit positive. */
  balance_minor: number
}

export interface ClosingPreview {
  year: FinancialYear
  lines: ClosingLine[]
  /** Profit positive. */
  result_minor: number
  result_account: { id: string; code: string; name: string }
  blocked_code?: string
}

/** Groups of the uses the books rely on, in the order shown. */
export const LEDGER_ROLE_GROUPS = ['core', 'stock', 'assets'] as const
export type LedgerRoleGroup = typeof LEDGER_ROLE_GROUPS[number]

/** One use the books rely on (debtors, VAT to pay, stock, ...) and the account that has it. */
export interface LedgerRoleStatus {
  role: Exclude<LedgerRole, ''>
  group: LedgerRoleGroup
  /** It takes a profit and loss account (else a balance sheet one). */
  profit_and_loss: boolean
  /** null while the chart has no account for it. */
  account: { id: string; code: string; name: string } | null
  /** The account has entries made by hand or brought in: the use stays on it. */
  in_use: boolean
  /** The account only has entries posted from documents: moving the use books them again on the new account. */
  rebooks: boolean
}
