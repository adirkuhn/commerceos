// Handing packed orders over to a courier or a carrier (backend/api/handover).

// A package: an order's active label.
export interface HandoverPackage {
  shipment_id: string
  sales_order_id: string
  order_number: string
  barcode: string
  // The label's carrier id (9001 = own delivery).
  carrier: number
  recipient_name: string
  postal_code: string
  city: string
  packed_at?: string | null
  courier_id: string | null
}

export interface HandoverPackages {
  data: HandoverPackage[]
  meta: { total: number; page: number; per_page: number }
}

export interface HandoverItem {
  shipment_id: string
  sales_order_id: string
  order_number: string
  barcode: string
  recipient_name: string
  postal_code: string
  city: string
}

export interface Handover {
  id: string
  // "courier:<id>" or "carrier:<key>".
  handler: string
  created_by: string
  created_at: string
  items: HandoverItem[]
}
