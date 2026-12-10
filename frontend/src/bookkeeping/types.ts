// Mirrors backend/api/bookkeeping/openapi.yaml and api/ledger/openapi.yaml.

export type VatCodeKind = 'sales' | 'purchase' | 'journal'

export interface VatCode {
  id: string
  // Names a seeded code (sales_high); empty for one the shop added.
  key: string
  name: string
  kind: VatCodeKind
  // 2100 is 21%.
  rate_basis_points: number
  // Boxes of the VAT return, e.g. ["1a"].
  boxes: string[]
  active: boolean
  position: number
  // Set on an OSS code: the EU country whose VAT it charges a consumer
  // there. OSS codes are picked by invoicing itself and edited under
  // Bookkeeping > VAT > OSS, so pickers and the code list leave them out.
  country?: string | null
  // The sales code a product without its own is sold at.
  is_default: boolean
  // Sales codes: the revenue account a line without a category books its
  // turnover on; null books it on the sales account.
  revenue_account_id?: string | null
}

export interface TaxCountry {
  country: string
  vat_codes: boolean
  // Charts of accounts the shop can start from.
  chart_schemes: string[]
}

export interface ChartSectionOption {
  code: string
  name: string
  // Standard accounts the section adds.
  accounts: number
  // Ticked by default.
  suggested: boolean
}

export interface ChartHeading {
  code: string
  name: string
  sections: ChartSectionOption[]
}

export interface ChartScheme {
  id: string
  name: string
  version: string
  source: string
  headings: ChartHeading[]
}

export interface Chart {
  // null until the chart is set up; scheme '' is an empty chart.
  setup: ChartSetup | null
  schemes: ChartScheme[]
}

// Why a chart cannot be reset (api/ledger ChartResetBlocker).
export type ChartResetBlocker = 'imported' | 'own_entries' | 'vat_filed' | 'year_closed' | 'accounts_in_use'

export interface ChartSetup {
  scheme: string
  set_up_at: string
  // Bookkeeping started; false while the chart is held: nothing is posted
  // until the shop checked the account uses and started it.
  confirmed: boolean
  // Empty when the chart can be reset.
  reset_blocked_by: ChartResetBlocker[]
}

export type LedgerAccountType =
  | 'fixed_assets' | 'current_assets' | 'liquid_assets' | 'equity' | 'provisions' | 'long_term_liabilities'
  | 'current_liabilities' | 'revenue' | 'cost_of_sales' | 'expenses' | 'financial' | 'taxes'

export type LedgerRole = '' | 'debtors' | 'creditors' | 'vat_payable' | 'input_vat' | 'bank' | 'cash' | 'sales' | 'result' | 'suspense'
  | 'stock' | 'goods_received' | 'cost_of_sales' | 'stock_differences' | 'price_differences'
  | 'fixed_assets' | 'accumulated_depreciation' | 'depreciation' | 'disposal_result' | 'exchange_result' | 'payment_fees'

export interface LedgerAccount {
  id: string
  code: string
  name: string
  type: LedgerAccountType
  taxonomy: string
  role: LedgerRole
  /** Kept for history and reports, not offered for new bookings. */
  archived: boolean
  /** Only from listLedgerAccounts(token, { usage: true }). */
  usage?: LedgerAccountUsage
}

export interface LedgerAccountUsage {
  /** Has journal entries: its type stays. */
  booked: boolean
  /** Anything refers to it: it can be archived, not deleted. */
  used: boolean
}

/** The accounts to offer for a booking: the ones not archived, and any of
 * keep (what is picked already) so a picker still shows it. */
export function offered(accounts: LedgerAccount[], ...keep: (string | null | undefined)[]): LedgerAccount[] {
  return accounts.filter(a => !a.archived || keep.includes(a.id))
}

export const LEDGER_TYPES: LedgerAccountType[] = [
  'fixed_assets', 'current_assets', 'liquid_assets', 'equity', 'provisions', 'long_term_liabilities',
  'current_liabilities', 'revenue', 'cost_of_sales', 'expenses', 'financial', 'taxes',
]

// The types on the profit and loss account; the others are on the
// balance sheet.
export const PROFIT_AND_LOSS_TYPES: LedgerAccountType[] = ['revenue', 'cost_of_sales', 'expenses', 'financial', 'taxes']

// What a shop's recent document lines use most, most used first. A
// category '' is the sales account.
export interface LineUsage {
  vat_code_ids: string[]
  category_ids: string[]
}
