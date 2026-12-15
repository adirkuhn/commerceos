// The shop's own deliveries (backend api/deliveries).

// LocalDelivery is the day and time range the shop delivers an order
// itself; slot_start/slot_end are "HH:MM", empty when no range was booked.
export interface LocalDelivery {
  date: string
  slot_start: string
  slot_end: string
  presence_confirmed_at?: string | null
}

export interface DeliverySettings {
  // Shipping method ids the shop delivers itself (never a carrier label).
  own_delivery_methods: string[]
  // Categories marked cold chain on the delivery list (their subcategories too).
  cold_chain_category_ids: string[]
}

export interface DeliveryRecipient {
  name: string
  company: string
  address_1: string
  address_2: string
  postcode: string
  city: string
  country: string
  phone: string
  email: string
}

export interface DeliveryStopLine {
  name: string
  // null for a line not linked to a SKU.
  sku_id?: string | null
  sku_code: string
  quantity: number
  cold_chain: boolean
}

export interface DeliveryStop {
  sales_order_id: string
  number: string
  status: string
  slot_start: string
  slot_end: string
  presence_confirmed_at?: string | null
  recipient: DeliveryRecipient
  customer_note: string
  has_cold_chain: boolean
  lines: DeliveryStopLine[]
}

export interface DeliveryDay {
  date: string
  stops: DeliveryStop[]
}
