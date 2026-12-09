// Recurring invoices (backend/api/invoices/openapi.yaml).

export type RecurringUnit = 'week' | 'month' | 'quarter' | 'year'

export interface RecurringLine {
  description: string
  quantity_milli: number
  unit_price_minor: number
  vat_code_id: string
  ledger_account_id?: string | null
}

export interface RecurringInput {
  customer_id: string
  reference: string
  // null: the shop's currency.
  currency: string | null
  prices_include_tax: boolean
  language: '' | 'en' | 'nl' | 'pt-BR' | null
  payment_term_days: number | null
  workflow_id: string | null
  notes: string
  layout_id: string | null
  every: number
  unit: RecurringUnit
  start_date: string
  end_date: string | null
  auto_send: boolean
  lines: RecurringLine[]
}

export interface RecurringInvoice extends Required<Omit<RecurringInput, 'language' | 'currency'>> {
  id: string
  customer_name: string
  currency: string
  language: string
  next_date: string
  active: boolean
  ended: boolean
  created_at: string
  updated_at: string
}
