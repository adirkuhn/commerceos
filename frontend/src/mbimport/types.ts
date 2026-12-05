export type ImportState = 'queued' | 'running' | 'done' | 'failed' | 'cancelled'

export type StepKind = 'ledger_accounts' | 'tax_rates' | 'sales_invoices' | 'purchase_invoices' | 'receipts' | 'contacts'
  | 'financial_accounts' | 'financial_mutations' | 'assets'

export interface ImportStep {
  kind: StepKind
  total: number
  done: number
  failed: number
}

export interface ImportProblem {
  step: string
  source_id: string
  message: string
  at: string
}

export interface MoneybirdImport {
  id: string
  administration_id: string
  administration_name: string
  state: ImportState
  step: number
  steps: ImportStep[]
  failures: number
  last_error: string
  next_run_at: string
  created_at: string
  finished_at?: string | null
  problems: ImportProblem[]
  problem_count: number
}

export interface Administration {
  id: string
  name: string
  country: string
  currency: string
}

/** An import that may still run: the page keeps checking on it. */
export const isActive = (s: ImportState) => s === 'queued' || s === 'running'
