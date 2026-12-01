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
  lines: SavedQuoteLine[]
}

export interface QuoteInput {
  reference_text: string
  quote_date?: string
  valid_until: string | null
  prices_include_tax: boolean
  customer_id?: string | null
  discount_basis_points: number
  currency_code?: string
  layout_id?: string | null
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

export interface ConvertQuoteResult {
  sales_order_id: string
  number: string
  needs_stock_review: boolean
}
