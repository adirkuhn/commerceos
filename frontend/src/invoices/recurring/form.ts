import { formatQuantity, parseMinor, parseQuantity } from '../numbers'
import { newLine, type DraftLine } from '../draft'
import type { RecurringInput, RecurringInvoice, RecurringUnit } from './types'

// The recurring invoice form as the editor holds it: numbers as typed.
export interface RecurringForm {
  customer: { id: string; name: string; email: string } | null
  reference: string
  pricesIncludeTax: boolean
  notes: string
  layoutId: string | null
  every: string
  unit: RecurringUnit
  startDate: string
  endDate: string
  autoSend: boolean
  // The workflow its invoices follow; null takes the customer's, then the default.
  workflowId: string | null
  lines: DraftLine[]
}

export function isoDay(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

/** Tomorrow, the earliest a recurring invoice can start. */
export function tomorrow(today = new Date()): string {
  const d = new Date(today)
  d.setDate(d.getDate() + 1)
  return isoDay(d)
}

export function formFrom(r: RecurringInvoice | null, language: string, today = new Date()): RecurringForm {
  if (!r) {
    return { customer: null, reference: '', pricesIncludeTax: false, notes: '', layoutId: null, every: '1', unit: 'month',
      startDate: tomorrow(today), endDate: '', autoSend: false, workflowId: null, lines: [newLine()] }
  }
  return {
    customer: { id: r.customer_id, name: r.customer_name, email: '' }, reference: r.reference, pricesIncludeTax: r.prices_include_tax,
    notes: r.notes, layoutId: r.layout_id, every: String(r.every), unit: r.unit, startDate: r.start_date, endDate: r.end_date ?? '',
    autoSend: r.auto_send, workflowId: r.workflow_id ?? null,
    lines: r.lines.map((l, i) => ({ key: `rec-${i}`, description: l.description, quantity: formatQuantity(l.quantity_milli, language),
      unitPrice: (l.unit_price_minor / 100).toFixed(2), vatCodeId: l.vat_code_id, productId: null, skuId: null,
      ledgerAccountId: l.ledger_account_id ?? null })),
  }
}

export type FormProblem = 'customer' | 'lines' | 'line' | 'every' | 'start'

/** The form as the API takes it, or what is still missing. */
export function toRecurringInput(f: RecurringForm, today = new Date()): { input: RecurringInput | null; problem: FormProblem | null; badLines: string[] } {
  const typed = f.lines.filter(l => l.description.trim() || l.unitPrice.trim())
  const badLines = typed.filter(l => !l.description.trim() || !l.vatCodeId || !parseQuantity(l.quantity) || parseMinor(l.unitPrice || '0') === null).map(l => l.key)
  const every = Number(f.every)
  let problem: FormProblem | null = null
  if (!f.customer) problem = 'customer'
  else if (typed.length === 0) problem = 'lines'
  else if (badLines.length) problem = 'line'
  else if (!Number.isInteger(every) || every < 1 || every > 52) problem = 'every'
  else if (!f.startDate || f.startDate < tomorrow(today)) problem = 'start'
  if (problem) return { input: null, problem, badLines }
  return {
    problem: null, badLines,
    input: {
      customer_id: f.customer!.id, reference: f.reference.trim(), prices_include_tax: f.pricesIncludeTax, notes: f.notes, layout_id: f.layoutId,
      every, unit: f.unit, start_date: f.startDate, end_date: f.endDate || null, auto_send: f.autoSend,
      workflow_id: f.workflowId,
      lines: typed.map(l => ({ description: l.description.trim(), quantity_milli: parseQuantity(l.quantity)!, unit_price_minor: parseMinor(l.unitPrice || '0')!, vat_code_id: l.vatCodeId!,
        ledger_account_id: l.ledgerAccountId })),
    },
  }
}
