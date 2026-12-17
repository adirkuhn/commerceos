// The money part of the Today page (GET /financial-overview, api/statements).

export type OverviewSection = 'cash' | 'receivables' | 'payables' | 'vat' | 'oss' | 'profit' | 'attention'

export interface OverviewCashAccount {
  ledger_account_id: string
  financial_account_id?: string
  name: string
  kind?: 'bank' | 'cash' | 'card' | 'payment_provider'
  balance_minor: number
  last_import_at?: string
}

export interface OverviewOpen {
  total_minor: number
  overdue_minor: number
  documents: number
  overdue: number
}

export interface OverviewVat {
  period_id: string
  start: string
  end: string
  status: 'open' | 'due' | 'filed'
  payable_minor: number
  deadline: string
}

export interface OverviewOss {
  start: string
  end: string
  over: boolean
  vat_minor: number
  deadline: string
}

export interface OverviewProfit {
  from: string
  to: string
  compare_from: string
  compare_to: string
  revenue_minor: number
  result_minor: number
  compare_revenue_minor: number
  compare_result_minor: number
}

export interface OverviewAttention {
  posting_problems: number
  open_transactions: number
  draft_documents: number
  // Invoices an order rule issued without recording their order's payment.
  rule_payment_failed: number
  missing_roles: ('stock' | 'fixed_assets')[]
}

export interface FinancialOverview {
  today: string
  currency: string
  ledger: boolean
  cash?: { total_minor: number; accounts: OverviewCashAccount[] }
  receivables?: OverviewOpen
  payables?: OverviewOpen
  vat?: OverviewVat
  oss?: OverviewOss
  profit?: OverviewProfit
  attention?: OverviewAttention
  unavailable: OverviewSection[]
}
