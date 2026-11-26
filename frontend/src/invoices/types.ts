// Mirrors backend/api/invoices/openapi.yaml.

export type InvoiceStatus = 'draft' | 'issued'
export type InvoiceLanguage = 'en' | 'nl' | 'pt-BR'

export interface BillTo {
  name: string
  attention: string
  address_1: string
  address_2: string
  postcode: string
  city: string
  country: string
  email: string
  vat_number: string
}

export interface InvoiceLine {
  id: string
  description: string
  // Thousandths: 1500 is 1.5.
  quantity_milli: number
  // Including VAT when the invoice's prices do.
  unit_price_minor: number
  vat_code_id: string | null
  vat_rate_basis_points: number
  product_id: string | null
  sku_id: string | null
  amount_minor: number
}

export interface RateTotal { rate_basis_points: number; net_minor: number; vat_minor: number }

export interface Totals {
  net_minor: number
  vat_minor: number
  gross_minor: number
  by_rate: RateTotal[]
}

export interface Invoice {
  id: string
  // Empty while a draft.
  number: string
  status: InvoiceStatus
  // Issued and past its due date.
  overdue: boolean
  customer_id: string | null
  sales_order_id: string | null
  bill_to: BillTo
  reference: string
  currency: string
  prices_include_tax: boolean
  language: InvoiceLanguage
  issue_date: string | null
  due_date: string | null
  payment_term_days: number
  notes: string
  lines: InvoiceLine[]
  totals: Totals
  created_at: string
  updated_at: string
}

export interface LineInput {
  description: string
  quantity_milli: number
  unit_price_minor: number
  vat_code_id: string | null
  product_id?: string | null
  sku_id?: string | null
}

// A draft as a whole; left-out fields take the customer's, then the
// shop's defaults.
export interface DraftInput {
  customer_id?: string | null
  bill_to?: BillTo
  reference?: string
  currency?: string
  prices_include_tax?: boolean
  language?: InvoiceLanguage
  issue_date?: string | null
  payment_term_days?: number | null
  notes?: string
  lines?: LineInput[]
}

export type InvoiceListFilter = { status?: InvoiceStatus; q?: string; customer_id?: string; sales_order_id?: string }
