/** One line's amounts before and after a till discount is spread over it. */
export interface DiscountSpreadLine {
  line_id: string
  name: string
  total_before_minor_units: number
  total_after_minor_units: number
  total_tax_before_minor_units: number
  total_tax_after_minor_units: number
  total_includes_tax: boolean
}

export type POSDiscountStatus = 'repairable' | 'repaired' | 'invoiced' | 'posted' | 'still_off'

/** An older till sale whose discount was never taken off its lines. */
export interface POSDiscountOrder {
  order_id: string
  number: string
  currency_code: string
  status: POSDiscountStatus
  total_minor_units: number
  discount_total_minor_units: number
  lines_before_minor_units: number
  lines_after_minor_units: number
  lines: DiscountSpreadLine[]
}

/** One batch of the till-discount repair (POST /sales-order-backfills/pos-discounts). */
export interface POSDiscountBatch {
  applied: boolean
  processed: number
  orders: POSDiscountOrder[]
  skipped: POSDiscountOrder[]
  errors: string[]
  next_cursor: string | null
}

export type OffTotalCheck = 'total' | 'vat'

/** An order whose lines do not add up to it (GET /sales-order-backfills/off-total). */
export interface OrderOffTotal {
  id: string
  number: string
  origin: string
  currency_code: string
  occurred_at: string
  total_minor_units: number
  lines_total_minor_units: number
  tax_total_minor_units: number
  lines_tax_minor_units: number
  discount_total_minor_units: number
}

export interface OrdersOffTotalPage {
  orders: OrderOffTotal[]
  next_cursor: string | null
}
