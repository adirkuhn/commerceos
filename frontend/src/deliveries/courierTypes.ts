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
  delivery_date: string
  distance_km?: number | null
  rate: Rate
  amount_minor: number
}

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
  status: 'paid' | 'voided'
  paid_at: string
  voided_at?: string | null
  lines: PayoutLine[]
}

export interface PayCourierInput {
  courier_id: string
  from: string
  to: string
  sales_order_ids: string[]
  invoice_reference: string
  note: string
}
