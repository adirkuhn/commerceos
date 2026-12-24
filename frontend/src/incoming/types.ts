// Incoming documents (api/incoming): purchase invoices and receipts to pay
// and book, credit notes the supplier pays back, and general documents to
// keep. Amounts are minor units, quantities thousandths (1500 is 1.5).

import { unitPriceE4Of, unitPriceFields } from './unitPrice'

export type IncomingKind = 'purchase_invoice' | 'receipt' | 'credit_note' | 'general'
export type IncomingStatus = 'draft' | 'booked'
export type IncomingPaymentState = 'open' | 'overdue' | 'partly_paid' | 'paid' | 'overpaid'
export type DuplicateReason = 'same_file' | 'same_reference' | 'same_amount'

export const KINDS: IncomingKind[] = ['purchase_invoice', 'receipt', 'credit_note', 'general']

/** How a kind's amounts, typed in as printed, count in what is owed: a
 * credit note's settlement and payments are negative (the supplier owes
 * the shop), so they are shown and typed in turned around. */
export function kindSign(kind: IncomingKind): 1 | -1 {
  return kind === 'credit_note' ? -1 : 1
}

export interface IncomingLine {
  id: string
  description: string
  quantity_milli: number
  /** The unit price rounded to the cent. */
  unit_price_minor: number
  /** The exact unit price, 2 to 4 decimals ("1.879"). */
  unit_price: string
  vat_code_id?: string | null
  vat_rate_basis_points: number
  ledger_account_id?: string | null
  amount_minor: number
}

export interface IncomingAttachment {
  id: string
  file_name: string
  content_type: string
  size_bytes: number
  from_purchase_order: boolean
  created_at: string
}

export interface IncomingPayment {
  id: string
  paid_on: string
  amount_minor: number
  note: string
  // The bank transaction it was matched from; null when typed in.
  bank_transaction_id: string | null
  bank_link: '' | 'manual' | 'rule'
}

/** Where a filled-in value came from: read from the file (sure, or to
 * check), or the supplier's earlier documents and payment term. */
export type ReadingMark = 'read' | 'unsure' | 'memory'
export type ReadingField = 'kind' | 'supplier' | 'reference' | 'document_date' | 'due_date' | 'currency' | 'prices_include_tax' | 'lines' | 'line_categories'

export interface ReadSupplier {
  name?: string
  vat_number?: string
  kvk?: string
  iban?: string
  email?: string
  website?: string
  address1?: string
  zipcode?: string
  city?: string
  country?: string
  phone?: string
}

/** What read a value: an e-invoice, a PDF's text, a scan or photo (OCR) or the shop's AI connection. */
export type ReadingSource = 'e_invoice' | 'text' | 'ocr' | 'ai'
/** A detail of the sender that can be the same as a supplier's. */
export type MatchedDetail = 'vat_number' | 'kvk' | 'iban' | 'email_domain' | 'name' | 'address' | 'zipcode' | 'phone'

/** What read a filled-in field and why its value was taken. */
export interface FieldOrigin {
  /** '' when the value is not from the file. */
  source: '' | ReadingSource
  reason: '' | 'supplier_match' | 'words' | 'payment_term' | 'totals' | 'header' | 'receipt' | 'vat_summary'
  matched: MatchedDetail[]
  words: string[]
}

/** What read a filled-in line; its category and VAT code when they are from
 * an earlier document of the supplier or the supplier's default. */
export interface LineOrigin {
  /** '' for a line the user changed. */
  source: '' | ReadingSource
  category: '' | 'earlier' | 'supplier'
  vat: '' | 'earlier' | 'supplier'
  document_id?: string | null
}

/** What reading the document's file did to the draft. */
export interface IncomingReading {
  status: 'pending' | 'done' | 'failed' | 'unreadable'
  source: '' | ReadingSource
  error_code: string
  marks: Partial<Record<ReadingField, ReadingMark>>
  /** More about the marked fields; empty for a reading from before they were kept. */
  origins: Partial<Record<ReadingField, FieldOrigin>>
  /** One per line of the document, by position; empty when not known. */
  line_origins: LineOrigin[]
  touched: string[]
  supplier: ReadSupplier
  read_total_minor?: number | null
  memory_document_id?: string | null
  read_at?: string | null
  /** Other lines a new reading proposed; absent when there is nothing to choose. */
  line_choice?: LineChoice | null
  /** How many times the shop's AI connection was asked to read the document. */
  ai_reads: number
  /** How many times it may be asked per document. */
  ai_reads_max: number
}

/**
 * A supplier here with the name of the sender read, nothing else telling
 * them apart: suggested when making a supplier of the sender would make a
 * new one, never used until the user picks it.
 */
export interface SupplierSuggestion {
  id: string
  name: string
}

/** A line a reading proposes, not (yet) the document's. */
export interface ReadLine {
  description: string
  quantity_milli: number
  /** The unit price rounded to the cent. */
  unit_price_minor: number
  /** The exact unit price, 2 to 4 decimals ("1.879"). */
  unit_price: string
  vat_code_id?: string | null
  vat_rate_basis_points: number
  ledger_account_id?: string | null
  amount_minor: number
}

/** A new reading's lines, waiting for the user to choose them or keep their own. */
export interface LineChoice {
  lines: ReadLine[]
  prices_include_tax: boolean
  totals: IncomingDocument['totals']
}

export interface Remembered {
  description_key: string
  ledger_account_id?: string | null
  vat_code_id?: string | null
  document_id?: string | null
}

/** What a supplier's earlier documents and settings give a new document. */
export interface SupplierHints {
  payment_term_days?: number | null
  default_ledger_account_id?: string | null
  usual?: Remembered | null
  lines: Remembered[]
}

export interface IncomingEmail {
  from: string
  subject: string
  received_at?: string | null
}

export interface IncomingDocument {
  id: string
  kind: IncomingKind
  status: IncomingStatus
  supplier_id?: string | null
  supplier_name?: string
  reference: string
  /** On a credit note, the supplier's number of the invoice it corrects; '' otherwise. */
  corrects_reference: string
  document_date?: string | null
  due_date?: string | null
  currency: string
  // In another currency than the shop's: 1 unit of the shop's currency in
  // this currency, typed in on a draft or fixed once booked; null otherwise.
  exchange_rate?: string | null
  gross_in_shop_currency?: number | null
  prices_include_tax: boolean
  notes: string
  purchase_order_id?: string | null
  /** The delivery of that order (a finished scanner booking) this invoice is for. */
  delivery_id?: string | null
  lines: IncomingLine[]
  totals: { net_minor: number; vat_minor: number; self_assessed_vat_minor?: number; gross_minor: number; by_rate: { rate_basis_points: number; net_minor: number; vat_minor: number; self_assessed?: boolean }[] }
  settlement: { paid_minor: number; balance_minor: number; state?: IncomingPaymentState }
  payments: IncomingPayment[]
  attachments: IncomingAttachment[]
  possible_duplicate: boolean
  reading?: IncomingReading | null
  /** The mail the document came in with; absent for an upload. */
  email?: IncomingEmail
  created_at: string
  updated_at: string
}

export interface IncomingLineInput {
  description: string
  quantity_milli: number
  unit_price_minor: number
  /** The exact unit price with a dot and up to 4 decimals; wins over unit_price_minor. */
  unit_price?: string
  vat_code_id: string | null
  ledger_account_id: string | null
}

export interface IncomingInput {
  kind: IncomingKind | null
  supplier_id: string | null
  reference: string
  corrects_reference: string | null
  document_date: string | null
  due_date: string | null
  currency: string
  prices_include_tax: boolean
  notes: string
  lines: IncomingLineInput[]
}

export interface IncomingFilter {
  kind?: IncomingKind
  status?: IncomingStatus
  state?: IncomingPaymentState
  supplier_id?: string
  from?: string
  to?: string
  q?: string
}

/** One delivery of a purchase order: a finished scanner booking and what came in. */
export interface IncomingDelivery {
  id: string
  arrived_at?: string | null
  quantity: number
  value_minor: number
  invoice_ids: string[]
}

export interface IncomingDuplicate {
  id: string
  kind: IncomingKind
  status: IncomingStatus
  reference: string
  supplier_name: string
  document_date?: string | null
  currency: string
  gross_minor: number
  reasons: DuplicateReason[]
}

/** Where a document came in from. */
export type IncomingSource = 'upload' | 'email' | 'purchase_order' | 'bookkeeping_import'

/** A document as the list of possible duplicates shows it. */
export interface IncomingDuplicateSummary {
  id: string
  kind: IncomingKind
  status: IncomingStatus
  supplier_id?: string | null
  supplier_name: string
  reference: string
  document_date?: string | null
  currency: string
  /** As the books count it: negative on a credit note; 0 without lines. */
  gross_minor: number
  paid_minor: number
  payments: number
  files: string[]
  has_preview: boolean
  sources: IncomingSource[]
  created_at: string
}

export interface BulkOutcome { id: string; ok: boolean; error_code?: string }

/** The input that saves a document as it is. */
export function toInput(d: IncomingDocument): IncomingInput {
  return {
    kind: d.kind, supplier_id: d.supplier_id ?? null, reference: d.reference, corrects_reference: d.corrects_reference ?? '',
    document_date: d.document_date ?? null,
    due_date: d.due_date ?? null, currency: d.currency, prices_include_tax: d.prices_include_tax, notes: d.notes,
    lines: d.lines.map(l => ({
      description: l.description, quantity_milli: l.quantity_milli, ...unitPriceFields(unitPriceE4Of(l)),
      vat_code_id: l.vat_code_id ?? null, ledger_account_id: l.ledger_account_id ?? null,
    })),
  }
}
