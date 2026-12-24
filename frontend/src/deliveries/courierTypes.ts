// Couriers and what they are paid (backend api/deliveries: couriers,
// assignments, payouts). Amounts are minor units excluding VAT.

export interface Rate {
  fixed_minor: number
  per_km_minor: number
}

export interface MethodRate extends Rate {
  shipping_method: string
}

export type CourierKind = 'person' | 'company'

export interface Courier {
  id: string
  name: string
  kind: CourierKind
  email: string
  phone: string
  currency_code: string
  vat_rate_basis_points: number
  default_rate: Rate
  method_rates: MethodRate[]
  active: boolean
  created_at: string
  updated_at: string
}

export interface CourierInput {
  name: string
  kind: CourierKind
  email: string
  phone: string
  currency_code: string
  vat_rate_basis_points: number
  default_rate: Rate
  method_rates: MethodRate[]
  active: boolean
}

export interface DeliveryAssignment {
  sales_order_id: string
  courier_id: string
  delivery_date: string
  distance_km?: number | null
  order_number: string
  shipping_method: string
  shipping_method_title: string
  recipient_name: string
  recipient_city: string
  assigned_at: string
}

export interface SkippedOrder {
  sales_order_id: string
  code: string
}

export interface Totals {
  subtotal_minor: number
  vat_minor: number
  total_minor: number
}

export interface StatementLine {
  sales_order_id: string
  order_number: string
  delivery_date: string
  shipping_method: string
  shipping_method_title: string
  recipient_name: string
  recipient_city: string
  distance_km?: number | null
  rate: Rate
  amount_minor: number
  needs_km: boolean
  payout_id?: string | null
  // The order's customer; null for a guest order.
  customer_id?: string | null
}

export interface CourierStatement {
  courier: Courier
  from: string
  to: string
  lines: StatementLine[]
  unpaid: Totals
  needs_km: number
}

export interface PayoutLine {
  sales_order_id: string
  order_number: string
  shipping_method: string
  shipping_method_title: string
  recipient_name: string
  recipient_city: string
  customer_id?: string | null
  delivery_date: string
  distance_km?: number | null
  rate: Rate
  amount_minor: number
}

export interface PayoutFile {
  id: string
  file_name: string
  content_type: string
  size_bytes: number
  // The file is private: GET /deliveries/payouts/{id}/files/{fileId}
  // (opened in a tab by a file link).
  uploaded_at: string
}

// open: still to pay; paid: marked paid with the day the money went out.
export type PayoutStatus = 'open' | 'paid' | 'voided'

export interface Payout {
  id: string
  courier_id: string
  courier_name: string
  currency_code: string
  period_from: string
  period_to: string
  vat_rate_basis_points: number
  totals: Totals
  invoice_reference: string
  note: string
  status: PayoutStatus
  created_at: string
  paid_at?: string | null
  paid_on?: string | null
  voided_at?: string | null
  // How many deliveries it pays (lines and files are empty in a list).
  deliveries: number
  lines: PayoutLine[]
  files: PayoutFile[]
}

export interface PayoutList {
  items: Payout[]
  total: number
}

export interface CreatePayoutInput {
  courier_id: string
  from: string
  to: string
  sales_order_ids: string[]
  note: string
}

export interface MarkPayoutPaidInput {
  paid_on: string
  invoice_reference: string
  note: string
}
