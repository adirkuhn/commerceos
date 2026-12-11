// What reading a document's file did, for the document page: which form
// fields came from the file or the supplier's earlier documents, merging a
// finished reading into a form the user is typing in, and the supplier's
// hints for lines the user has not given a category yet.
import type { IncomingReading, LineOrigin, ReadingField, ReadingMark, ReadingSource, SupplierHints } from './types'

/** The form fields a reading may fill; lines and their categories apart. */
export const FORM_FIELDS = ['kind', 'supplier_id', 'reference', 'document_date', 'due_date', 'currency', 'prices_include_tax'] as const
type FormField = typeof FORM_FIELDS[number]

const FIELD_OF: Record<FormField, ReadingField> = {
  kind: 'kind', supplier_id: 'supplier', reference: 'reference', document_date: 'document_date', due_date: 'due_date',
  currency: 'currency', prices_include_tax: 'prices_include_tax',
}

export function readingField(f: FormField): ReadingField {
  return FIELD_OF[f]
}

/** A reading still running. */
export function isReading(r?: IncomingReading | null): boolean {
  return r?.status === 'pending'
}

/** The mark a field shows: only while the field still holds what was filled in. */
export function markOf(r: IncomingReading | null | undefined, field: ReadingField, unchanged: boolean): ReadingMark | null {
  if (!r || !unchanged || r.touched.includes(field)) return null
  return r.marks[field] ?? null
}

/** What read the file, the AI connection last; the document's own source for an older reading. */
export function sourcesOf(r: IncomingReading): ReadingSource[] {
  const seen = new Set([...Object.values(r.origins).map(o => o.source), ...r.line_origins.map(l => l.source)])
  const known = (['e_invoice', 'text', 'ocr', 'ai'] as const).filter(s => seen.has(s))
  return known.length > 0 ? known : [r.source || 'text']
}

interface OriginLine {
  description: string
  quantity: string
  price: string
  vat_code_id: string | null
  ledger_account_id: string | null
}

/**
 * Where each line came from, while it still holds what was filled in: a
 * line typed in has none, nor has one whose place is not known anymore.
 */
export function lineOriginsOf(r: IncomingReading | null | undefined, lines: OriginLine[], saved: OriginLine[]): (LineOrigin | null)[] {
  if (!r || lines.length !== saved.length || r.line_origins.length !== lines.length) return lines.map(() => null)
  return lines.map((l, i) => {
    const s = saved[i], o = r.line_origins[i]
    if (l.description !== s.description || l.quantity !== s.quantity || l.price !== s.price) return null
    return { ...o, category: l.ledger_account_id === s.ledger_account_id ? o.category : '', vat: l.vat_code_id === s.vat_code_id ? o.vat : '' }
  })
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)

/**
 * Merges what a reading filled in (before -> after, both as forms) into the
 * form the user has: a field the user changed meanwhile stays theirs.
 */
export function mergeReading<F extends object>(form: F, before: F, after: F): F {
  const f = form as Record<string, unknown>, b = before as Record<string, unknown>, a = after as Record<string, unknown>
  const out: Record<string, unknown> = { ...f }
  for (const k of [...FORM_FIELDS, 'lines'] as string[]) {
    if (same(f[k], b[k])) out[k] = a[k]
  }
  return out as F
}

/** A line description as remembered (backend: incoming.DescriptionKey). */
export function descriptionKey(s: string): string {
  const words = (s.toLowerCase().match(/\p{L}+/gu) ?? []).filter(w => [...w].length > 1)
  return [...words.join(' ')].slice(0, 120).join('')
}

interface HintedLine {
  description: string
  vat_code_id: string | null
  ledger_account_id: string | null
}

/**
 * Gives lines without a category or VAT code what the supplier's earlier
 * documents had for the same description, else usually, else its default
 * category. Returns the lines and whether any changed.
 */
export function applyHints<L extends HintedLine>(lines: L[], hints: SupplierHints): { lines: L[]; changed: boolean } {
  const byKey = new Map(hints.lines.map(l => [l.description_key, l]))
  let changed = false
  const out = lines.map(l => {
    const r = byKey.get(descriptionKey(l.description)) ?? hints.usual ?? null
    let next = l
    const category = l.ledger_account_id ?? r?.ledger_account_id ?? hints.default_ledger_account_id ?? null
    if (!l.ledger_account_id && category) next = { ...next, ledger_account_id: category }
    if (!l.vat_code_id && r?.vat_code_id) next = { ...next, vat_code_id: r.vat_code_id }
    if (next !== l) changed = true
    return next
  })
  return { lines: out, changed }
}

/** The due date a supplier's payment term gives a date ('' when none). */
export function dueFromTerm(date: string, days?: number | null): string {
  if (!date || days == null) return ''
  const d = new Date(`${date}T00:00:00Z`)
  if (Number.isNaN(d.getTime())) return ''
  d.setUTCDate(d.getUTCDate() + days)
  return d.toISOString().slice(0, 10)
}
