import { parseMinor } from '../invoices/numbers'
import type { JournalLine, OpeningLineInput } from './types'

/** A line as typed in: amounts are text until posted. */
export interface DraftLine {
  key: number
  account: string
  description: string
  debit: string
  credit: string
  /** Who owes the amount, or is owed it (opening balance only). */
  party?: DraftParty
}

export interface DraftParty {
  kind: 'customer' | 'supplier'
  id: string
  name: string
}

let nextKey = 1

export function emptyLine(): DraftLine {
  return { key: nextKey++, account: '', description: '', debit: '', credit: '' }
}

const text = (minor: number) => (minor ? (minor / 100).toFixed(2) : '')

/** Lines of a posted entry, to start editing from. */
export function draftFrom(lines: JournalLine[]): DraftLine[] {
  return lines.map(l => {
    const draft: DraftLine = { key: nextKey++, account: l.ledger_account_id, description: l.description, debit: text(l.debit_minor), credit: text(l.credit_minor) }
    const id = l.customer_id ?? l.supplier_id
    if (id) draft.party = { kind: l.customer_id ? 'customer' : 'supplier', id, name: l.party_name ?? id }
    return draft
  })
}

function amount(s: string): number | null {
  if (s.trim() === '') return 0
  const n = parseMinor(s)
  return n === null || n < 0 ? null : n
}

const blank = (l: DraftLine) => l.account === '' && l.description.trim() === '' && l.debit.trim() === '' && l.credit.trim() === ''

export interface DraftTotals {
  debit: number
  credit: number
  /** Debit minus credit; zero when balanced. */
  difference: number
}

/** What the lines typed so far come to; amounts that don't read count as 0. */
export function totals(lines: DraftLine[]): DraftTotals {
  let debit = 0
  let credit = 0
  for (const l of lines) {
    debit += amount(l.debit) ?? 0
    credit += amount(l.credit) ?? 0
  }
  return { debit, credit, difference: debit - credit }
}

export type DraftProblem = 'amount' | 'bothSides' | 'account' | 'tooFew' | 'unbalanced'

/**
 * The lines to post, or the first problem with them. Blank lines are left
 * out, so an extra empty row at the bottom is harmless.
 */
export function toInput(lines: DraftLine[]): { lines: OpeningLineInput[] } | { problem: DraftProblem } {
  const out: OpeningLineInput[] = []
  for (const l of lines) {
    if (blank(l)) continue
    const debit = amount(l.debit)
    const credit = amount(l.credit)
    if (debit === null || credit === null) return { problem: 'amount' }
    if (debit > 0 && credit > 0) return { problem: 'bothSides' }
    if (debit === 0 && credit === 0) return { problem: 'amount' }
    if (l.account === '') return { problem: 'account' }
    out.push({ ledger_account_id: l.account, debit_minor: debit, credit_minor: credit, description: l.description.trim(),
      ...(l.party ? { [`${l.party.kind}_id`]: l.party.id } : {}) })
  }
  if (out.length < 2) return { problem: 'tooFew' }
  const sum = out.reduce((s, l) => s + l.debit_minor - l.credit_minor, 0)
  if (sum !== 0) return { problem: 'unbalanced' }
  return { lines: out }
}

/** Whether the lines hold anything at all. */
export function isEmpty(lines: DraftLine[]): boolean {
  return lines.every(blank)
}

const pad = (n: number) => String(n).padStart(2, '0')

export function today(): string {
  const d = new Date()
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

/** The calendar year the day falls in. */
export function yearOf(day: string): { from: string; to: string } {
  const y = day.slice(0, 4)
  return { from: `${y}-01-01`, to: `${y}-12-31` }
}
