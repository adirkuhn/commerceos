export type PurchaseOrderStatus = 'draft' | 'sent' | 'partially_received' | 'received' | 'cancelled' | 'needs_review'

export interface PurchaseOrder {
  id: string
  tenant_id: string
  // Nil when uploaded without a supplier picked up front -- the PO starts
  // needs_review until one is linked or created via the review UI's
  // one-click "create supplier" action.
  supplier_id?: string | null
  // Nil until stock is actually received against this PO -- assigned at
  // the first booking/receiving action, never required at order time.
  warehouse_id?: string | null
  status: PurchaseOrderStatus
  currency_code: string
  expected_date?: string | null
  notes: string
  // AI/deterministic extraction suggestions from the uploaded document,
  // set only while supplier_id is nil -- '' means no suggestion.
  suggested_supplier_name?: string
  suggested_currency_code?: string
  // Set when a document attached to this PO has the same content as a
  // document attached to a *different* PO -- tenant-wide, not scoped to
  // supplier.
  is_potential_duplicate: boolean
  duplicate_of_purchase_order_id?: string | null
  // Computed, never edited directly -- sum of quantity*unit_cost_minor_units
  // across every line item (products and charge rows alike).
  total_minor_units: number
  created_at: string
  updated_at: string
}

// LineItemType: 'product' is an actual item that needs a SKU match.
// Anything else is a charge/adjustment row that must never be forced
// through product matching. (The backend stores an unclassified row as ''
// but always sends it as 'product' -- see the procurement contract.)
export type LineItemType = 'product' | 'shipping' | 'discount' | 'credit_note' | 'fee' | 'other_charge'

export interface PurchaseOrderLineItem {
  id: string
  tenant_id: string
  purchase_order_id: string
  sku_id?: string | null
  raw_sku: string
  raw_description: string
  // Ordinal place on the source document -- API list responses are always
  // sorted by this.
  position: number
  // product_name/sku_code are display-only -- set only when sku_id is
  // linked (by GetPurchaseOrder), null otherwise.
  product_name?: string | null
  sku_code?: string | null
  quantity: number
  // How many stock units one purchased item represents -- almost always 1.
  // Above 1 when the supplier sells a case/box that isn't itself a catalog
  // product (e.g. "Rapadurinha 36x25gr" linked to the individual 25g unit
  // SKU with this set to 36).
  units_per_purchased_item: number
  unit_cost_minor_units: number
  line_type: LineItemType
  // False when line_type came from the AI's classification and hasn't been
  // reviewed by a human yet.
  line_type_confirmed: boolean
  // Informational only, parsed from the source document when it printed a
  // lot/batch code and expiry date next to the line (common on supplier
  // invoices) -- '' / null means no suggestion. Never applied to a real
  // inventory batch by itself; the scanner app's booking screen pre-fills
  // its lot number/expiry inputs from these, but a human still has to
  // confirm at booking time.
  suggested_lot_number?: string
  suggested_expiry_date?: string | null
  created_at: string
  updated_at: string
}

export interface PurchaseOrderDocument {
  id: string
  purchase_order_id: string
  // The file is private: GET /procurement/purchase-order-documents/{id}/file
  // (opened in a tab by a file link).
  file_name: string
  content_type: string
  // Set when another document with the same content already exists on
  // this PO or another PO from the same supplier -- not a block, just a
  // heads-up.
  is_potential_duplicate: boolean
  created_at: string
}

export interface PurchaseOrderDetail {
  purchase_order: PurchaseOrder
  line_items: PurchaseOrderLineItem[]
  documents: PurchaseOrderDocument[]
}

export interface CreatePurchaseOrderInput {
  supplier_id: string
  warehouse_id?: string | null
  currency_code: string
  expected_date?: string | null
  notes?: string
}

export interface UpdatePurchaseOrderInput {
  supplier_id: string
  warehouse_id?: string | null
  status: PurchaseOrderStatus
  currency_code: string
  expected_date?: string | null
  notes?: string
}

export interface AddLineItemInput {
  sku_id?: string | null
  raw_sku?: string
  raw_description: string
  quantity: number
  // Defaults to 1 server-side when omitted.
  units_per_purchased_item?: number
  unit_cost_minor_units: number
  line_type?: LineItemType
}

export type UpdateLineItemInput = AddLineItemInput

export type DocumentParsingJobStatus = 'pending' | 'running' | 'completed' | 'failed'

export interface DocumentParsingJob {
  id: string
  tenant_id: string
  purchase_order_id: string
  document_id: string
  status: DocumentParsingJobStatus
  error_message: string
  created_at: string
  started_at?: string | null
  finished_at?: string | null
}

export interface CreatePurchaseOrderFromDocumentInput {
  // Omit to upload without picking a supplier -- the resulting PO starts
  // needs_review until one is linked or created via the review UI.
  supplier_id?: string
  warehouse_id?: string
  currency_code: string
  expected_date?: string
  file: File
}

export interface LinkLineItemInput {
  sku_id: string
  // Defaults to 1 server-side when omitted.
  units_per_purchased_item?: number
}

export interface CreateSupplierAndAssignInput {
  name: string
}

export interface CreateProductAndLinkLineItemInput {
  product_name: string
  sku_code: string
  barcode?: string
  price_minor_units?: number
  currency_code: string
}

export type ReceivingParsingJobStatus = 'pending' | 'running' | 'completed' | 'failed'

export interface ReceivingParsingJob {
  id: string
  tenant_id: string
  receiving_record_id: string
  status: ReceivingParsingJobStatus
  error_message: string
  created_at: string
  started_at?: string | null
  finished_at?: string | null
}

export type ReceivingRecordStatus = 'pending_review' | 'applied'

export interface ReceivingRecord {
  id: string
  tenant_id: string
  purchase_order_id: string
  // The file: GET /procurement/receiving-records/{id}/invoice-file.
  invoice_file_name: string
  content_type: string
  status: ReceivingRecordStatus
  is_potential_duplicate: boolean
  created_at: string
  updated_at: string
}

export type DiscrepancyType = 'quantity_mismatch' | 'missing_item' | 'unexpected_item' | 'expiry_mismatch' | 'damaged_item'

export type DiscrepancyStatus = 'open' | 'acknowledged'

export interface ReceivingDiscrepancy {
  id: string
  tenant_id: string
  receiving_record_id: string
  // Nil for unexpected_item, since there's no PO line item to point at.
  line_item_id?: string | null
  type: DiscrepancyType
  expected_qty: number
  received_qty: number
  details: string
  // Invoice expiry date (YYYY-MM-DD) for expiry_mismatch; render with
  // useDateFormat -- details never contains the date.
  expiry_date?: string | null
  status: DiscrepancyStatus
  acknowledged_at?: string | null
  created_at: string
}

export interface ReceivingRecordDetail {
  receiving_record: ReceivingRecord
  discrepancies: ReceivingDiscrepancy[]
}

export interface MissingBookingItemReport {
  booking_id: string
  purchase_order_id: string
  completed_at?: string | null
  line_item_id: string
  sku_id?: string | null
  sku_code?: string | null
  product_name?: string | null
  raw_description: string
  expected_qty: number
  scanned_qty: number
  missing_qty: number
}

export interface DamagedLostBookingItemReport {
  booking_id: string
  purchase_order_id: string
  completed_at?: string | null
  scan_id: string
  sku_id: string
  sku_code?: string | null
  product_name?: string | null
  action_type: 'damaged' | 'lost'
  quantity: number
  reason: string
  scanned_at: string
  scanned_by: string
}

export interface BookingDiscrepancyReport {
  missing_items: MissingBookingItemReport[]
  damaged_lost: DamagedLostBookingItemReport[]
}

export interface APIError {
  code: string
  message: string
}

export interface APIResponse<T> {
  data: T | null
  error: APIError | null
}

// ── Supplier issues (api/supplierissues) ────────────────────────────────────

// Where an issue was recorded; with source_id it identifies the issue.
export type SupplierIssueSource = 'booking_shortfall' | 'booking_scan' | 'receiving_discrepancy'
export type SupplierIssueKind = 'missing' | 'damaged' | 'lost'
// open = not reported yet; claimed = reported, waiting on the supplier;
// resolved = settled (credit note, replacement).
export type SupplierIssueStatus = 'open' | 'claimed' | 'resolved'

export interface SupplierIssueRef {
  source: SupplierIssueSource
  source_id: string
}

// One missing, damaged or lost item of a purchase order. Quantities are in
// stock units.
export interface SupplierIssue extends SupplierIssueRef {
  kind: SupplierIssueKind
  line_item_id?: string | null
  sku_id?: string | null
  // Our own names; null when unknown.
  sku_code?: string | null
  product_name?: string | null
  // The PO line as the supplier wrote it -- what the supplier recognises.
  supplier_sku: string
  supplier_description: string
  // Missing only.
  expected_qty?: number | null
  received_qty?: number | null
  quantity: number
  reason: string
  reported_by: string
  occurred_at: string
  status: SupplierIssueStatus
  status_note: string
  status_updated_at?: string | null
}

export interface SupplierContact {
  id: string
  name: string
  email: string
}

export interface SupplierIssueList {
  purchase_order_id: string
  supplier?: SupplierContact | null
  // A delivery is being booked now; its scans show once it is finished.
  booking_in_progress: boolean
  issues: SupplierIssue[]
}

export interface EmailSupplierIssuesInput {
  to: string
  subject: string
  // Plain text.
  body: string
  issues: SupplierIssueRef[]
}

export interface EmailSupplierIssuesResult {
  sent_to: string
  // Issues that went from open to claimed.
  claimed: number
}

// The shop's Message Center template for some issues (#409): what the
// email (or the copied text) starts from, in the shop's language.
export interface SupplierIssuesEmail {
  // The supplier's address; '' when it has none.
  to: string
  subject: string
  body: string
  template_key: 'supplier_issues'
}
