// The Shipping module's setup (backend/api/shippingsetup).

// Who carries a parcel: a built-in key (postnl, dpd, dhl, gls, ups, bpost,
// own) or the id of one of the shop's own carriers.
export interface Carrier {
  key: string
  name: string
  built_in: boolean
}

// How a label is made: a shipping connection, or "internal" for orders
// the shop delivers itself.
export interface ShippingProvider {
  id: string
  kind: string
  store_url: string
  enabled: boolean
  // The built-in carriers it ships; the internal provider also ships every
  // one of the shop's own carriers.
  carriers: string[]
}

export interface MethodMapping {
  id: string
  shipping_method: string
  carrier: string
  // Provider ids in order of preference.
  providers: string[]
  created_at: string
  updated_at: string
}

export interface MethodMappingInput {
  shipping_method: string
  carrier: string
  providers: string[]
}

export interface ShippingSuggestion {
  mapped: boolean
  provider_id?: string | null
  carrier?: string | null
  carrier_id?: number | null
}

export const INTERNAL_PROVIDER = 'internal'
