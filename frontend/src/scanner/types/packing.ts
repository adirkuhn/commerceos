import { PickingSessionLineItem, StockShortfall } from './picking'

// ── Packing ──────────────────────────────────────────────────────────────────
// Where an order is scanned, adjusted (substitutes, extra items, refunds)
// and labelled -- picking is optional. See backend domain/oms/packing.go.

export type PackingSessionStatus = 'in_progress' | 'completed'

export interface PackingSession {
  id: string
  sales_order_id: string
  status: PackingSessionStatus
  started_at: string
  completed_at?: string | null
  completed_by: string
  locked_by?: string | null
  locked_at?: string | null
  locked_since?: string | null
}

export type PackScanActionType = 'pack' | 'substitute' | 'freebie' | 'new_item' | 'refund'

// A packing row: 'pack' records box contents; the rest are order changes
// staged until the session completes (see backend PackScan). Field meanings
// for changes mirror PickScan's.
export interface PackScan {
  id: string
  session_id: string
  // Null for a freebie/new item -- it becomes a line only on completion.
  line_item_id: string | null
  sku_id: string
  action_type: PackScanActionType
  quantity: number
  original_quantity_covered?: number | null
  return_to_stock?: boolean
  price_minor_units?: number | null
  reason?: string
  scanned_at: string
  scanned_by: string
  replayed_at?: string | null
  // Staff chose to ship without this substitute or extra item (no stock)
  // when completing -- nothing replaced the line, nothing was added.
  shipped_without?: boolean
}

// What a screen shows for the SKU a scan puts in the box -- a substitute's
// or extra item's is on no order line.
export interface PackScanSKU {
  sku_id: string
  sku_code: string
  product_id: string
  product_name: string
  // The variant's chosen image; null shows the product's first image.
  featured_media_id: string | null
}

export interface PackingSessionDetail {
  session: PackingSession
  // Reuses the same loosely-typed line item shape as PickingSessionDetail.
  line_items: PickingSessionLineItem[]
  scans: PackScan[]
  // Every SKU the scans put in the box, once each.
  skus?: PackScanSKU[]
}

export interface ScanPackItemInput {
  // Exactly one of code/sku_id is required.
  code?: string
  sku_id?: string
  quantity?: number
  // Defaults to 'pack'. freebie/new_item add an extra item (any SKU) --
  // new_item needs price_minor_units; reason is its name/comment.
  action_type?: 'pack' | 'freebie' | 'new_item'
  price_minor_units?: number
  reason?: string
}

export interface ScanPackItemResult {
  scan: PackScan
}

export interface MissingPackItem {
  line_item_id: string
  name: string
  expected_qty: number
  packed_qty: number
}

// completed:false means nothing was applied or completed -- stock_shortfalls
// lists what needs a decision (resolutions) before finishing again.
export interface CompletePackingResult {
  completed: boolean
  session?: PackingSession
  missing_items?: MissingPackItem[]
  stock_shortfalls?: StockShortfall[]
  // The customer is told what packing refunded or replaced (sent after).
  customer_message?: boolean
}

// Staff's choice on the review screen to tell the customer what packing
// refunded or replaced (#297). send left out: the order's default.
// The languages a customer message can be written in (#297 part 4).
export type MessageLanguage = 'en' | 'nl' | 'pt-BR'

export interface PackingCustomerMessageChoice {
  send?: boolean
  note?: string
  // Staff's choice of language for this message; left out, the customer's,
  // the order's or the shop's.
  language?: MessageLanguage
  // Make it the customer's language from now on.
  remember_language?: boolean
}

export type PackingMessageKind = 'none' | 'refund' | 'replacement' | 'both'
// ready, or why the message would not go.
export type PackingMessageState = 'ready' | 'no_rule' | 'rule_disabled' | 'template_disabled' | 'no_recipient'

// GET /packing-sessions/{id}/customer-message: which message fits, whether
// it is on by default (off for Bol orders) and the real text in the
// shop's template.
// What a packing session's changes come to in money, VAT included (#335):
// the refunded items less the items added with a price. Nothing is
// charged automatically: still_to_pay stays open on the invoice.
export interface PackingSettlement {
  currency_code: string
  refunded_minor_units: number
  added_minor_units: number
  to_pay_back_minor_units: number
  still_to_pay_minor_units: number
}

export interface PackingCustomerMessagePreview {
  change_kind: PackingMessageKind
  default_on: boolean
  money?: PackingSettlement
  message?: {
    state: PackingMessageState
    template_name: string
    channel: string
    recipient: string
    subject: string
    // The email's HTML, or the WhatsApp text.
    body: string
    // The language it is written in, and the one it is for: they differ
    // when the template has no words in it (then it goes in the shop's).
    language?: string
    wanted_language?: string
  } | null
}
