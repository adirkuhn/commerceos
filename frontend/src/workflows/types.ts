// Invoice workflows (backend/api/workflows/openapi.yaml).

export type WorkflowLanguage = 'en' | 'nl' | 'pt-BR'
export const WORKFLOW_LANGUAGES: WorkflowLanguage[] = ['en', 'nl', 'pt-BR']

export type PaymentTexts = Partial<Record<WorkflowLanguage, string>>

/** The values a payment text can name in braces, e.g. {amount}. */
export const PLACEHOLDERS = [
  'amount', 'unpaid', 'due_date', 'invoice_date', 'invoice_number', 'payment_reference',
  'iban', 'account_holder', 'company', 'customer', 'customer_first_name', 'order_number',
] as const
export type Placeholder = typeof PLACEHOLDERS[number]

/** The values a reminder's subject and text can name: a payment text's and which reminder, how late. */
export const REMINDER_PLACEHOLDERS = [...PLACEHOLDERS, 'reminder_count', 'days_overdue'] as const
export type ReminderPlaceholder = typeof REMINDER_PLACEHOLDERS[number]

/** Whether a workflow emails reminders for late invoices by itself, and when. */
export interface Reminders {
  on: boolean
  /** Days after the due date for the first. */
  first_after_days: number
  /** Days between later ones. */
  repeat_days: number
  /** How many in all. */
  max: number
}

/** The values a quote's online email can name. */
export const QUOTE_PLACEHOLDERS = ['quote_number', 'quote_date', 'valid_until', 'amount', 'company', 'customer', 'link'] as const
export type QuotePlaceholder = typeof QUOTE_PLACEHOLDERS[number]

/** How a workflow's quotes are answered online. */
export interface QuoteSettings {
  /** The customer can accept (with a signature) or decline through a link in the quote's email. */
  signing: boolean
  /** How long that link stays valid. */
  link_days: number
  /** The shop may sign before sending; shown once the customer signed. */
  shop_signs_first: boolean
  /** An accepted quote becomes a sales order, with its stock from order_warehouse_id. */
  auto_order: boolean
  order_warehouse_id: string | null
}

export const STANDARD_QUOTE_SETTINGS: QuoteSettings = { signing: false, link_days: 30, shop_signs_first: false, auto_order: false, order_warehouse_id: null }

/** Off; when switched on, a week after the due date, then every two weeks, three in all. */
export const STANDARD_REMINDERS: Reminders = { on: false, first_after_days: 7, repeat_days: 14, max: 3 }

export interface Workflow {
  id: string
  name: string
  payment_term_days: number
  /** How its invoices are numbered, e.g. {year}-{number:4}. */
  number_format: string
  /** The workflow's own texts; a language left out prints the standard one. */
  payment_texts: PaymentTexts
  standard_payment_texts: PaymentTexts
  reminders: Reminders
  /** Its reminder's subject and text by language; a language left out sends the standard one. */
  reminder_subjects: PaymentTexts
  reminder_texts: PaymentTexts
  standard_reminder_subjects: PaymentTexts
  standard_reminder_texts: PaymentTexts
  /** The email its invoices are sent with, by language; a language left out sends the standard one. */
  email_subjects?: PaymentTexts
  email_texts?: PaymentTexts
  standard_email_subjects?: PaymentTexts
  standard_email_texts?: PaymentTexts
  /** The payment text and email for an invoice with nothing left to pay; a language left out uses the standard one. */
  paid_payment_texts?: PaymentTexts
  paid_email_subjects?: PaymentTexts
  paid_email_texts?: PaymentTexts
  standard_paid_payment_texts?: PaymentTexts
  standard_paid_email_subjects?: PaymentTexts
  standard_paid_email_texts?: PaymentTexts
  /** How its quotes are answered online, and the email they go with for it. */
  quotes?: QuoteSettings
  quote_email_subjects?: PaymentTexts
  quote_email_texts?: PaymentTexts
  standard_quote_email_subjects?: PaymentTexts
  standard_quote_email_texts?: PaymentTexts
  is_default: boolean
  // The sender identity its documents go out as; null is the company profile.
  sender_identity_id?: string | null
  created_at: string
  updated_at: string
}

export interface WorkflowInput {
  name: string
  payment_term_days: number
  number_format: string
  payment_texts: PaymentTexts
  reminders: Reminders | null
  reminder_subjects: PaymentTexts | null
  reminder_texts: PaymentTexts | null
  email_subjects: PaymentTexts | null
  email_texts: PaymentTexts | null
  paid_payment_texts: PaymentTexts | null
  paid_email_subjects: PaymentTexts | null
  paid_email_texts: PaymentTexts | null
  quotes: QuoteSettings | null
  quote_email_subjects: PaymentTexts | null
  quote_email_texts: PaymentTexts | null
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

/** Names in braces that are no placeholder (of a payment text, unless known says otherwise), each once. */
export function unknownPlaceholders(text: string, known: readonly string[] = PLACEHOLDERS): string[] {
  const out: string[] = []
  for (const m of text.matchAll(/\{([a-z_]+)\}/g)) {
    const name = m[1]
    if (!known.includes(name) && !out.includes(name)) out.push(name)
  }
  return out
}

/** Texts in every language: own, else the standard one. */
export function textsOrStandard(own: PaymentTexts | undefined, standard: PaymentTexts): PaymentTexts {
  return Object.fromEntries(WORKFLOW_LANGUAGES.map(l => [l, own?.[l] || standard[l] || '']))
}
