import type { SendState } from '../documents/sendOnce'
// Quote editor and saved quotes (backend/api/quotes/openapi.yaml).

// One quote line as kept in the URL; unitPrice is set only when the price
// was typed over the discounted one.
export interface QuoteLine {
  productId: string
  skuId: string
  quantity: number
  unitPrice?: number
  // Another VAT code than the product's; left out keeps the product's.
  vatCodeId?: string
  // The line's category (a revenue account); left out: the sales account.
  ledgerAccountId?: string
}

// Mirrors backend/api/quotes/openapi.yaml.
export type QuoteStatus = 'draft' | 'final' | 'sent' | 'accepted' | 'rejected' | 'expired'
export const QUOTE_STATUSES: readonly QuoteStatus[] = ['draft', 'final', 'sent', 'accepted', 'rejected', 'expired']

export interface QuoteSigner {
  name: string
  email?: string
  ip?: string
  user_agent?: string
  signed_at: string
}

// Where a quote stands online: its link, the shop's signature and the
// customer's answer, with its workflow's settings.
export interface QuoteAnswering {
  status: QuoteStatus
  signing: boolean
  shop_signs_first: boolean
  link_expires_at: string | null
  answer: 'accepted' | 'rejected' | null
  answered_at: string | null
  shop_signer: QuoteSigner | null
  customer_signer: QuoteSigner | null
  reject_reason: string
}

export interface QuoteCustomer {
  id: string
  name: string
  email: string
}

export interface SavedQuoteSummary {
  id: string
  // null while the quote is a draft: it takes its number when made final.
  number: number | null
  reference: string | null
  // What the quote is about, in the shop's words; may be empty.
  reference_text: string
  quote_date: string
  // The last day the offer stands.
  valid_until: string | null
  customer: QuoteCustomer | null
  currency_code: string
  discount_basis_points: number
  line_count: number
  total_minor_units: number
  // When the quote last went to its customer; null when never.
  sent_at: string | null
  // Where it stands today (read, never stored).
  status: QuoteStatus
  created_at: string
  updated_at: string
}

// A product line, or a free line: no product ('' ids), its own
// description and VAT code.
export interface SavedQuoteLine {
  product_id: string
  sku_id: string
  description?: string
  vat_code_id?: string | null
  ledger_account_id?: string | null
  quantity: number
  unit_price_minor_units: number
  line_total_minor_units: number
}

export interface SavedQuote extends SavedQuoteSummary {
  prices_include_tax: boolean
  // The layout it prints in; null for the shop's default.
  layout_id: string | null
  // The sender identity it goes out as. On a draft null follows its
  // workflow's; once final null is the company profile.
  sender_identity_id?: string | null
  lines: SavedQuoteLine[]
}

export interface QuoteInput {
  reference_text: string
  quote_date: string | null
  valid_until: string | null
  prices_include_tax: boolean
  customer_id: string | null
  discount_basis_points: number
  currency_code: string | null
  layout_id: string | null
  lines: QuoteInputLine[]
}

export interface QuoteInputLine {
  product_id?: string
  sku_id?: string
  description?: string
  vat_code_id?: string | null
  ledger_account_id?: string | null
  quantity: number
  unit_price_minor_units: number
}

export interface SavedQuotePage {
  quotes: SavedQuoteSummary[]
  total: number
}

export interface QuoteStockCheckLine {
  product_id: string
  sku_id: string
  quantity: number
  available: number
  short: number
}

export interface QuoteStockCheck {
  lines: QuoteStockCheckLine[]
  has_shortfall: boolean
}

// How a quote was (or will be) sent.
export interface QuoteSend {
  id: string
  method: 'email' | 'manual'
  scheduled_for: string | null
  sent_at: string | null
  failed_at: string | null
  cancelled_at: string | null
  // A planned email nobody has taken, sent or cancelled yet.
  waiting: boolean
  state: SendState
  // Kept only while a planned email waits.
  recipients?: string[]
  // The email carried a link to answer the quote online.
  online?: boolean
  created_at: string
}

// The email a quote goes with unless changed.
export interface QuoteEmail {
  to: string[]
  subject: string
  body: string
  language: string
  // The Message Center template the words are from (#409); left out for
  // a workflow's own online quote text.
  template_key?: 'quote' | 'quote_online'
}

export type QuoteBulkAction = 'send' | 'mark-sent' | 'finalise' | 'delete'

export interface QuoteBulkOutcome {
  id: string
  ok: boolean
  error_code?: string
}

export interface ConvertQuoteResult {
  sales_order_id: string
  number: string
  needs_stock_review: boolean
}
