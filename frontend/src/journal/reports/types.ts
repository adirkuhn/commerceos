// Mirrors backend/api/statements/openapi.yaml.

export type AccountType =
  | 'fixed_assets' | 'current_assets' | 'liquid_assets' | 'equity' | 'provisions' | 'long_term_liabilities' | 'current_liabilities'
  | 'revenue' | 'cost_of_sales' | 'expenses' | 'financial' | 'taxes'

export interface StatementRow {
  account_id: string
  code: string
  name: string
  // The account's code in the standard chart (RGS); empty when it has none.
  taxonomy: string
  // One per column.
  amounts: number[]
}

export interface StatementGroup {
  // The standard chart heading (RGS); empty when the accounts have none.
  heading_code: string
  heading_name: string
  rows: StatementRow[]
  totals: number[]
}

export interface StatementSection {
  type: AccountType
  groups: StatementGroup[]
  totals: number[]
}

export interface BalanceSheet {
  dates: string[]
  assets: StatementSection[]
  liabilities: StatementSection[]
  // The profit not yet closed into equity.
  result: number[]
  // result per financial year not closed yet, newest first.
  open_years: OpenYear[]
  total_assets: number[]
  total_liabilities: number[]
  balanced: boolean
}

// OpenYear is a year's profit not closed into equity yet, per column.
export interface OpenYear {
  // "2026", or "2025/2026" for a year across two calendar years.
  year: string
  from: string
  to: string
  amounts: number[]
}

export interface DateRange { from: string; to: string }

export interface ProfitAndLoss {
  ranges: DateRange[]
  sections: StatementSection[]
  gross_margin: number[]
  result: number[]
}

export type AgeingSide = 'debtors' | 'creditors'

// The document type of a sales invoice in the reports.
export const INVOICE_DOC = 'invoice'

export interface AgedItem {
  document_id: string
  document_type: typeof INVOICE_DOC | 'incoming_document'
  number: string
  date: string
  due_date?: string | null
  days: number
  bucket: number
  open_minor: number
}

export interface PartyAgeing {
  party_id: string
  name: string
  buckets: number[]
  total: number
  items: AgedItem[]
}

export interface Ageing {
  side: AgeingSide
  date: string
  parties: PartyAgeing[]
  totals: number[]
  total: number
}

export type DocLang = 'nl' | 'en' | 'pt-BR'
export type FileFormat = 'pdf' | 'csv'

export interface StockValuationRow {
  sku_id: string
  sku_code: string
  name: string
  quantity: number
  /** null without a cost price. */
  unit_cost?: number | null
  value: number
}

export interface StockValuation {
  date: string
  rows: StockValuationRow[]
  total: number
  unvalued: number
  /** The stock account's balance; null while the shop does not keep stock in the books. */
  booked?: number | null
  difference?: number | null
}

// The financial reports under Reports (cash flow, revenue and costs over
// time, revenue per customer / costs per supplier, VAT per code).

export type CashCategory =
  | 'customers' | 'suppliers' | 'revenue' | 'expenses' | 'vat' | 'investing' | 'financing' | 'transfers' | 'unmatched' | 'other'

export interface CashFlowLine { category: CashCategory; in: number; out: number }

export interface CashAccount {
  // The ledger account; empty on the total.
  account_id: string
  code: string
  name: string
  opening: number
  closing: number
  in: number
  out: number
  lines: CashFlowLine[]
}

export interface CashFlow { range: DateRange; accounts: CashAccount[]; total: CashAccount }

export type Grain = 'month' | 'quarter'

export interface RevenueAndCosts {
  grain: Grain
  buckets: DateRange[]
  // The same buckets a year earlier; empty without compare.
  compare: DateRange[]
  // Amounts are one per bucket, then one per compared bucket.
  sections: StatementSection[]
  gross_margin: number[]
  result: number[]
}

export type PartySide = 'customers' | 'suppliers'

export interface PartyDocument { type: string; id: string; date: string; amount: number }

export interface PartyTotal { party_id: string; name: string; amount: number; documents: PartyDocument[] }

export interface PartyTotals { side: PartySide; range: DateRange; parties: PartyTotal[]; total: number }

export interface VatCodeRow {
  code_id: string
  name: string
  kind: 'sales' | 'purchase' | 'journal'
  rate_basis_points: number
  // The EU country of an OSS code; empty for the shop's own.
  country: string
  boxes: string[]
  base: number
  owed: number
  reclaim: number
}

export interface VatByCode { range: DateRange; rows: VatCodeRow[]; owed: number; reclaim: number }

/** What the fixed asset register adds up per asset and in total. */
export interface AssetRegisterAmounts {
  cost_start: number
  additions: number
  accumulated_start: number
  depreciation: number
  disposed_cost: number
  disposed_accumulated: number
  cost_end: number
  accumulated_end: number
  book_value_end: number
}

export interface AssetRegisterRow extends AssetRegisterAmounts {
  asset_id: string
  name: string
  purchase_date: string
  disposed_on?: string | null
}

export interface AssetRegister { from: string; to: string; rows: AssetRegisterRow[]; totals: AssetRegisterAmounts }
