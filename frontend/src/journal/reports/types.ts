// Mirrors backend/api/statements/openapi.yaml.

export type AccountType =
  | 'fixed_assets' | 'current_assets' | 'liquid_assets' | 'equity' | 'provisions' | 'long_term_liabilities' | 'current_liabilities'
  | 'revenue' | 'cost_of_sales' | 'expenses' | 'financial' | 'taxes'

export interface StatementRow {
  account_id: string
  code: string
  name: string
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
  total_assets: number[]
  total_liabilities: number[]
  balanced: boolean
}

export interface DateRange { from: string; to: string }

export interface ProfitAndLoss {
  ranges: DateRange[]
  sections: StatementSection[]
  gross_margin: number[]
  result: number[]
}

export type AgeingSide = 'debtors' | 'creditors'

export interface AgedItem {
  document_id: string
  document_type: 'invoice' | 'incoming_document'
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
