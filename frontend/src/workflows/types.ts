// Invoice workflows (backend/api/workflows/openapi.yaml).

export type WorkflowLanguage = 'en' | 'nl' | 'pt-BR'
export const WORKFLOW_LANGUAGES: WorkflowLanguage[] = ['en', 'nl', 'pt-BR']

export type PaymentTexts = Partial<Record<WorkflowLanguage, string>>

/** The values a payment text can name in braces, e.g. {amount}. */
export const PLACEHOLDERS = [
  'amount', 'unpaid', 'due_date', 'invoice_date', 'invoice_number', 'payment_reference',
  'iban', 'account_holder', 'company', 'customer',
] as const
export type Placeholder = typeof PLACEHOLDERS[number]

export interface Workflow {
  id: string
  name: string
  payment_term_days: number
  /** How its invoices are numbered, e.g. {year}-{number:4}. */
  number_format: string
  /** The workflow's own texts; a language left out prints the standard one. */
  payment_texts: PaymentTexts
  standard_payment_texts: PaymentTexts
  is_default: boolean
  created_at: string
  updated_at: string
}

export interface WorkflowInput {
  name: string
  payment_term_days: number
  number_format: string
  payment_texts: PaymentTexts
}

/** Numbers invoices 2026-0001, 2026-0002, … starting again each year. */
export const STANDARD_NUMBER_FORMAT = '{year}-{number:4}'

/** The parts a number format can name, for the insert buttons. */
export const NUMBER_TOKENS = ['{year}', '{number}', '{number:4}'] as const

/** The text a workflow prints in lang: its own, else the standard one. */
export function paymentText(w: Pick<Workflow, 'payment_texts' | 'standard_payment_texts'>, lang: WorkflowLanguage): string {
  return w.payment_texts[lang] || w.standard_payment_texts[lang] || ''
}

/** A text as saved: the standard one (or nothing) is left out, so it follows the standard. */
export function ownTexts(texts: PaymentTexts, standard: PaymentTexts): PaymentTexts {
  const out: PaymentTexts = {}
  for (const lang of WORKFLOW_LANGUAGES) {
    const text = (texts[lang] ?? '').trim()
    if (text && text !== (standard[lang] ?? '').trim()) out[lang] = text
  }
  return out
}

/** Names in braces that are no placeholder, each once. */
export function unknownPlaceholders(text: string): string[] {
  const out: string[] = []
  for (const m of text.matchAll(/\{([a-z_]+)\}/g)) {
    const name = m[1]
    if (!(PLACEHOLDERS as readonly string[]).includes(name) && !out.includes(name)) out.push(name)
  }
  return out
}
