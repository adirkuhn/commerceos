export const ACCOUNT_KINDS = ['bank', 'cash', 'card', 'payment_provider'] as const
export type AccountKind = typeof ACCOUNT_KINDS[number]

export const PROVIDERS = ['stripe', 'revolut', 'woo', 'other'] as const
export type Provider = typeof PROVIDERS[number] | ''

export interface BankAccount {
  id: string
  name: string
  kind: AccountKind
  provider: Provider
  iban: string
  currency: string
  active: boolean
  opening_balance_minor: number
  opening_date: string | null
  ledger_account_id: string | null
  balance_minor: number
  statement_balance_minor: number | null
  /** Of what the statement says more than the books: the part from before
   *  the books start that no opening balance covers (#327). */
  missing_opening_minor: number
  /** The rest: transactions since the books start not booked (yet). */
  unbooked_minor: number
  transactions: number
  last_import_at: string | null
  created_at: string
  updated_at: string
}

export interface BankAccountInput {
  name: string
  kind: AccountKind
  provider: Provider
  iban: string
  currency: string
  active: boolean
  opening_balance_minor: number
  opening_date: string | null
}

export type Source = 'file' | 'manual' | 'api'

// The kinds of document a bank transaction can be matched to.
export const MATCH_KIND = { invoice: 'invoice', incoming: 'incoming' } as const
export type MatchKind = typeof MATCH_KIND[keyof typeof MATCH_KIND]

// The hover card type of a matched document (entities/EntityLink).
export function matchEntity(kind: MatchKind): 'invoice' | 'incoming' {
  return kind === MATCH_KIND.invoice ? 'invoice' : 'incoming'
}

export interface BankTransaction {
  id: string
  account_id: string
  booking_date: string
  value_date: string | null
  amount_minor: number
  currency: string
  counterparty_name: string
  counterparty_iban: string
  description: string
  bank_reference: string
  source: Source
  import_id: string | null
  /** On a fee a payment provider kept: the payout transaction it was booked with. */
  payout_of: string | null
  // How much is matched, with the amount's sign, and what that makes it.
  linked_minor: number
  state: MatchState
  created_at: string
}

export type MatchState = 'unmatched' | 'partly' | 'matched'
export type LinkVia = 'manual' | 'auto' | 'rule'

export interface LinkedPayment {
  kind: MatchKind
  payment_id: string
  target_id: string
  label: string
  amount_minor: number
  via: LinkVia
}

export interface Allocation {
  id: string
  amount_minor: number
  ledger_account_id: string | null
  counter_account_id: string | null
  note: string
  via: LinkVia
  rule_id: string | null
  created_at: string
}

export interface Matches {
  transaction: BankTransaction
  payments: LinkedPayment[]
  allocations: Allocation[]
  /** Only when the transaction's date is in a closed year or filed VAT
   *  period: the first open day, where a match (or undoing one) is booked. */
  booked_on?: string
}

export type Reason = 'rf' | 'number' | 'amount' | 'iban' | 'name' | 'date' | 'batch'

export interface DocumentSuggestion {
  kind: MatchKind
  id: string
  number: string
  reference: string
  open_minor: number
  currency: string
  due_date: string | null
  party_name: string
  score: number
  /** The one suggestion that clearly stands out; the rest are only other possibilities. */
  best: boolean
  reasons: Reason[]
  /** Money going back: a refund to a customer, or a supplier's refund. */
  refund: boolean
  /** The downloaded payment batch the document is paid in. */
  batch_id: string | null
}

/** A match proposed for the shop to confirm: the one open document an unmatched transaction clearly pays. */
export interface MatchProposal {
  id: string
  transaction: BankTransaction
  kind: MatchKind
  document_id: string
  /** The invoice's number, the document's reference. */
  label: string
  party_name: string
  reasons: Reason[]
  created_at: string
}

export interface ProposalPage {
  data: MatchProposal[]
  meta: { total: number; page: number; per_page: number }
}

export interface ProposalRun {
  checked: number
  added: number
  dropped: number
  open: number
}

export interface ConfirmResult {
  confirmed: number
  skipped: number
}

export interface Suggestions {
  documents: DocumentSuggestion[]
  categories: { ledger_account_id: string; times: number }[]
  rule: BankRule | null
  providers: BankAccount[]
  /** Downloaded payment batches one debit could pay at once. */
  batches: PaymentBatch[]
}

/** A booked purchase invoice or receipt with money still to pay. */
export interface Payee {
  document_id: string
  reference: string
  supplier_name: string
  iban: string
  bic: string
  open_minor: number
  currency: string
  due_date: string | null
  in_open_batch: boolean
  /** The batch not paid yet that holds it; null when none does. */
  open_batch: OpenBatchRef | null
  /** Error code why it cannot be paid in full in a batch; "" when it can. */
  problem: string
}

export type BatchStatus = 'draft' | 'exported' | 'done'

/** sepa_file: a file to upload to the bank; revolut_draft: a payment draft put in Revolut Business. */
export type BatchMethod = 'sepa_file' | 'revolut_draft'

export interface OpenBatchRef {
  batch_id: string
  method: BatchMethod
  execution_date: string
  /** The file was downloaded, or Revolut has the payment draft. */
  sent: boolean
}

/** Whether batches can be paid through Revolut payment drafts, and from which accounts. */
export interface RevolutPayOptions {
  offered: boolean
  default_account_id: string
  account_ids: string[]
}

export interface PaymentBatchItem {
  id: string
  document_id: string
  amount_minor: number
  paid_minor: number
  creditor_name: string
  creditor_iban: string
  creditor_bic: string
  remittance: string
  creditor_reference: string
}

export interface PaymentBatch {
  id: string
  account_id: string
  method: BatchMethod
  execution_date: string
  status: BatchStatus
  exported_at: string | null
  total_minor: number
  open_minor: number
  items: PaymentBatchItem[]
  created_at: string
}

export interface PaymentBatchInput {
  method?: BatchMethod
  account_id: string
  execution_date: string
  items: { document_id: string; amount_minor?: number }[]
}

export interface BatchProblem { document_id: string; code: string; message: string }

export interface LinkInput {
  invoice_id?: string
  incoming_document_id?: string
  ledger_account_id?: string
  counter_account_id?: string
  amount_minor?: number
  note?: string
  /** With invoice_id or incoming_document_id: its payment typed in that waits for its bank transaction, linked instead of a new one. */
  payment_id?: string
}

/** A payment typed in by hand that waits for its bank transaction; positive. */
export interface WaitingPayment { id: string; paid_on: string; amount_minor: number }

/** The sales invoice or incoming document a payment is searched for. */
export interface PaymentTarget {
  kind: MatchKind
  id: string
  label: string
  currency: string
  /** What is still open of it, positive. */
  open_minor: number
  /** Money coming in pays it; else money going out. */
  money_in: boolean
  waiting_payments: WaitingPayment[]
}

export interface FoundTransaction {
  transaction: BankTransaction
  account_name: string
  /** As Matches.booked_on: the first open day, only for a locked date. */
  booked_on?: string
}

export interface TransactionSuggestion extends FoundTransaction {
  score: number
  /** The one transaction that clearly stands out. */
  best: boolean
  reasons: Reason[]
}

export interface PaymentSearch {
  target: PaymentTarget
  suggestions: TransactionSuggestion[]
  results: FoundTransaction[]
}

export interface PaymentSearchPage { data: PaymentSearch; meta: { total: number; page: number; per_page: number } }

export interface PaymentSearchFilter {
  invoice_id?: string
  incoming_document_id?: string
  q?: string
  from?: string
  to?: string
  amount_min?: number
  amount_max?: number
  page?: number
  per_page?: number
}

export interface ProviderOrder { order_id: string; number: string; paid_at: string; total_minor: number; currency: string }

/** estimated: orders less the payout; typed: from the provider's statement; unknown: no orders explain it. */
export type FeeDetail = 'estimated' | 'typed' | 'unknown' | 'report'

export interface Payout {
  from: string | null
  to: string
  orders: ProviderOrder[]
  gross_minor: number
  fee_minor: number
  fee_detail: FeeDetail
}

export interface PayoutBookingInput {
  provider_account_id: string
  /** null estimates the fee from the orders. */
  fee_minor: number | null
}

export interface PayoutBooking {
  split: { gross_minor: number; fee_minor: number; net_minor: number; fee_detail: FeeDetail }
  matches: Matches
}

export interface PaidLink { payment_id: string; transaction_id: string; account_id: string; account_name: string; booking_date: string }

export type RuleDirection = '' | 'in' | 'out'

export interface BankRuleInput {
  name: string
  position: number | null
  active: boolean
  direction: RuleDirection
  counterparty_contains: string
  counterparty_iban: string
  description_contains: string
  min_amount_minor: number | null
  max_amount_minor: number | null
  ledger_account_id: string | null
  counter_account_id: string | null
  auto: boolean
}

export interface BankRule extends BankRuleInput {
  id: string
  position: number
}

export interface BankTransactionInput {
  booking_date: string
  amount_minor: number
  counterparty_name: string
  counterparty_iban: string
  description: string
}

export interface TransactionFilter {
  account_id?: string
  from?: string
  to?: string
  direction?: 'in' | 'out'
  state?: 'open' | MatchState
  q?: string
  page?: number
  per_page?: number
}

export interface TransactionPage {
  data: BankTransaction[]
  meta: { total: number; page: number; per_page: number }
}

export type ImportFormat = 'camt' | 'mt940' | 'revolut' | 'csv' | 'api' | 'stripe_payouts' | 'payouts_csv' | 'revolut_payouts' | 'revolut_payout_statements'

export interface BankImport {
  id: string
  account_id: string
  format: ImportFormat
  file_name: string
  added: number
  skipped: number
  /** Rows the account already had from another source: they took this import's key instead of being added. */
  adopted: number
  created_at: string
}

export const DELIMITERS = ['comma', 'semicolon', 'tab', 'pipe'] as const
export type Delimiter = typeof DELIMITERS[number]

export const DATE_FORMATS = ['yyyy-mm-dd', 'dd-mm-yyyy', 'dd/mm/yyyy', 'mm/dd/yyyy', 'dd.mm.yyyy', 'yyyymmdd'] as const
export type DateFormat = typeof DATE_FORMATS[number]

export interface ImportPreview {
  format: ImportFormat
  delimiter: Delimiter | ''
  rows: string[][]
  mapped: boolean
}

export interface CsvMapping {
  delimiter: Delimiter
  decimal_comma: boolean
  date_format: DateFormat
  skip_rows: number
  date_column: number
  amount_column: number | null
  debit_column: number | null
  credit_column: number | null
  counterparty_column: number | null
  iban_column: number | null
  description_column: number | null
  reference_column: number | null
  // A provider's payout CSV: the payout a row is settled in, the fee kept.
  payout_column: number | null
  fee_column: number | null
  type_column: number | null
}

// What a column of a CSV to map can hold.
export const COLUMN_ROLES = ['date', 'amount', 'debit', 'credit', 'counterparty', 'iban', 'description', 'reference'] as const
// A payout report's columns: the date and amount (gross) of each movement,
// the provider's payout it is in and the fee kept on it, what kind of row it
// is (payment, refund, chargeback, fee), and what names it.
export const PAYOUT_COLUMN_ROLES = ['date', 'amount', 'fee', 'payout', 'type', 'description', 'reference'] as const
export type ColumnRole = typeof COLUMN_ROLES[number] | typeof PAYOUT_COLUMN_ROLES[number]

/** Live bank connections (/bank/connections). */
export type BankConnectionProvider = 'enablebanking' | 'revolut'
export type BankConnectionStatus = 'pending' | 'choose_accounts' | 'no_accounts' | 'linked' | 'failing' | 'expired'

/** An account the bank gave access to, waiting for the shop to choose whether to read it. */
export interface BankConnectionOffer {
  external_id: string
  name: string
  iban: string
  currency: string
  /** The shop's account with this IBAN, when it already holds transactions. */
  existing: BankOfferExisting | null
}

/** What the account an offer would be read into already holds. */
export interface BankOfferExisting {
  account_id: string
  account_name: string
  transactions: number
  first_booking: string
  last_booking: string
  /** The part of a first reading's period the account already has; null when none. */
  overlap_from: string | null
  overlap_to: string | null
  /** The day after the last transaction: where a reading starts when told to skip what is there. */
  start_after: string
}

/** What one reading of a connection brought in. */
export interface BankSyncResult { added: number; skipped: number; adopted: number }

/** Two rows that look like one transaction stored twice; keep is the row a merge keeps. */
// reason: why they look alike; amount_and_date is a weak pair (only the
// amount and date agree), offered where nothing else could be either half.
export type BankDuplicateReason = 'same_iban' | 'alike_text' | 'amount_and_date'
export interface BankDuplicatePair { keep: BankTransaction; drop: BankTransaction; reason: BankDuplicateReason }

/** The bank's reported balance against the account's own on the same day. */
export interface BankBalanceCheck {
  reported_minor: number
  reported_on: string
  /** Opening balance plus the transactions booked up to reported_on. */
  own_minor: number
  /** own_minor minus reported_minor. */
  difference_minor: number
}

export interface BankBalanceCheckResult {
  /** Null when no bank reported a booked balance. */
  check: BankBalanceCheck | null
  /** The balance types the bank gave when none was booked (#328); empty otherwise. */
  unusable_balance_types: string[]
}

export interface BankConnection {
  id: string
  provider: BankConnectionProvider
  bank_name: string
  country: string
  status: BankConnectionStatus
  valid_until: string | null
  last_synced_at: string | null
  /** Why the last reading failed (an error code); empty when it worked. */
  last_error_code: string
  next_attempt_at: string | null
  /** PEM public key a Revolut connection's requests are signed with; empty when unsigned. */
  signing_public_key: string
  accounts: { account_id: string; synced_at: string | null; sync_from: string | null }[]
  offers: BankConnectionOffer[]
  created_at: string
}

/** Which ways to connect the shop has on; all false while off. */
export interface ConnectionAvailability {
  enabled: boolean
  enable_banking: boolean
  revolut: boolean
}

export interface ConnectableBank {
  name: string
  country: string
  logo: string
  max_consent_days: number
}

/** A shop's live bank connection settings; never the key itself. */
export interface BankConnectionSettings {
  enabled: boolean
  enable_banking_app_id: string
  key_set_at: string | null
  /** Identifies the key; empty without one. */
  key_fingerprint: string
  /** What to register as the Enable Banking application's redirect. */
  redirect_url: string
  enable_banking_offered: boolean
  revolut_offered: boolean
  /** How many days a consent never given, or ended, stays before it is cleared away. */
  cleanup_after_days: number
  /** Suppliers can be paid through Revolut payment drafts. */
  revolut_drafts: boolean
  /** The account a Revolut draft pays from unless another is chosen; "" for none. */
  revolut_drafts_account_id: string
  /** This installation can make Revolut payment drafts. */
  revolut_drafts_offered: boolean
}

/** What a payment recorded twice is on: a sales invoice or a supplier's document. */
export type PaymentDuplicateKind = 'invoice' | 'incoming'
/** Who recorded a payment: by hand, the bank, an order rule, the bookkeeping import. */
export type PaymentDuplicateSource = 'manual' | 'bank' | 'order' | 'bookkeeping_import'

export interface PaymentDuplicatePayment {
  id: string
  paid_on: string
  amount_minor: number
  bank_transaction_id?: string | null
  booked_on_account: boolean
  source: PaymentDuplicateSource
  sources: PaymentDuplicateSource[]
  created_at: string
}

export interface PaymentDuplicateDocument {
  kind: PaymentDuplicateKind
  id: string
  number: string
  party: string
  currency: string
  owed_minor: number
  paid_minor: number
}

/**
 * A payment recorded twice on an overpaid document: keep stays (the one
 * matched with the bank, if one is), drop is removed by a merge.
 */
export interface PaymentDuplicatePair {
  document: PaymentDuplicateDocument
  keep: PaymentDuplicatePayment
  drop: PaymentDuplicatePayment
  reason: 'bank_and_recorded' | 'two_sources'
}

// A payment provider's payout, from its payout report (see PayoutsSection).
export type PayoutKind = 'charge' | 'refund' | 'dispute' | 'fee' | 'other'

// charges + refunds + disputes + other - fees = net
export interface PayoutTotals {
  charges_minor: number
  refunds_minor: number
  disputes_minor: number
  other_minor: number
  fees_minor: number
  net_minor: number
  lines: number
}

export interface ProviderPayout {
  id: string
  account_id: string
  import_id: string | null
  external_id: string
  paid_on: string
  bank_transaction_id: string | null
  fee_transaction_id: string | null
  totals: PayoutTotals
  created_at: string
}

export interface PayoutLine {
  id: string
  external_id: string
  kind: PayoutKind
  occurred_on: string
  gross_minor: number
  fee_minor: number
  net_minor: number
  payment_ref: string
  charge_ref: string
  description: string
  invoice_payment_id: string | null
  invoice_id: string | null
  invoice_number: string
  transaction_id: string | null
}

export interface ProviderPayoutDetail extends ProviderPayout {
  lines: PayoutLine[]
}

export interface PayoutPage {
  data: ProviderPayout[]
  meta: { total: number; page: number; per_page: number }
}

export interface PayoutBookingResult {
  fees_booked: number
  rows_matched: number
  rows_adopted: number
  lines_linked: number
  unlinked: number
  rows_added: number
  locked: string[]
}

export interface PayoutImportResult {
  import: BankImport
  added: number
  known: number
  payouts: ProviderPayout[]
  booking: PayoutBookingResult | null
  /** Payouts in another currency than the account's: not read. */
  /** currency: in another currency than the account's; incomplete: the report holds only part of the payout. */
  skipped: { external_id: string; currency: string; reason: 'currency' | 'incomplete' }[]
}

/** A provider account reading its payout reports automatically (#329). */
export interface PayoutSync {
  account_id: string
  connection_id: string
  sync_from: string
  synced_to?: string
  /** The last report stopped before the provider's latest data: more follows. */
  behind: boolean
  /** The provider is making a report. */
  pending: boolean
  last_synced_at?: string
  last_error_code?: string
  failures: number
  next_attempt_at?: string
}
