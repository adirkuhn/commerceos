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
  processed: boolean
  created_at: string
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
  q?: string
  page?: number
  per_page?: number
}

export interface TransactionPage {
  data: BankTransaction[]
  meta: { total: number; page: number; per_page: number }
}

export type ImportFormat = 'camt' | 'mt940' | 'revolut' | 'csv'

export interface BankImport {
  id: string
  account_id: string
  format: ImportFormat
  file_name: string
  added: number
  skipped: number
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
  amount_column?: number | null
  debit_column?: number | null
  credit_column?: number | null
  counterparty_column?: number | null
  iban_column?: number | null
  description_column?: number | null
  reference_column?: number | null
}

// What a column of a CSV to map can hold.
export const COLUMN_ROLES = ['date', 'amount', 'debit', 'credit', 'counterparty', 'iban', 'description', 'reference'] as const
export type ColumnRole = typeof COLUMN_ROLES[number]
