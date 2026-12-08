export type ImportState = 'queued' | 'running' | 'done' | 'failed' | 'cancelled'

export type StepKind = 'ledger_accounts' | 'tax_rates' | 'sales_invoices' | 'external_sales_invoices' | 'purchase_invoices' | 'receipts' | 'contacts'
  | 'financial_accounts' | 'financial_mutations' | 'assets' | 'originals'

/** What an import starts from. */
export interface ImportSetup {
  token_saved: boolean
  token_set_at: string | null
  /** No chart of accounts yet: the import sets it up from Moneybird's. */
  chart_from_moneybird: boolean
}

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
  // note: something the import set up (a VAT code it added), not a problem.
  note: boolean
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
  summary: ImportSummary
  reviews: ContactReview[]
  review_count: number
}

/** What the administration's contacts became. */
export interface ImportSummary {
  merged: number
  created: number
  to_review: number
}

export interface ContactParty {
  name: string
  email: string
  phone: string
  vat_number: string
  kvk_number: string
  street: string
  postal_code: string
  city: string
  country: string
}

export type PartyKind = 'customer' | 'supplier'
export type Decision = 'merge' | 'create'

/** A contact held because only its company name matched a record here. */
export interface ContactReview {
  kind: PartyKind
  source_id: string
  candidate_id: string
  candidate: ContactParty | null
  contact: ContactParty
  decision: Decision | null
  created_at: string
}

export interface Administration {
  id: string
  name: string
  country: string
  currency: string
}

/** Queued and not started yet: nothing counted, no failed run. */
export const notStarted = (j: MoneybirdImport) =>
  j.state === 'queued' && j.failures === 0 && j.steps.every(s => s.total === 0 && s.done === 0)

/** An import that may still run: the page keeps checking on it. */
export const isActive = (s: ImportState) => s === 'queued' || s === 'running'
