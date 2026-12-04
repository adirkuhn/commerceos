export const ENTRY_KINDS = ['manual', 'opening', 'auto', 'reversal'] as const
export type EntryKind = typeof ENTRY_KINDS[number]

export interface JournalLine {
  id: string
  position: number
  ledger_account_id: string
  debit_minor: number
  credit_minor: number
  description: string
}

export interface JournalSource {
  type: string
  id: string
  version: number
}

export interface JournalEntry {
  id: string
  kind: EntryKind
  entry_date: string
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
