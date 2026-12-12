// Route planning for the shop's own deliveries (backend api/deliveries:
// routing, routes).

// Whether a route planner (OpenRouteService) is connected, and the shop's
// sender address on one line, where routes start; null when none is set.
export interface DeliveryRouting {
  connected: boolean
  start?: string | null
}

export interface DeliveryRouteStop {
  sales_order_id: string
  order_number: string
  // The drive to this stop from the one before (the shop, for the first).
  leg_km?: number | null
}

// One courier's planned day, in driving order; not_placed could not be put
// on the map (outside the Netherlands or not in the address register).
export interface DeliveryRoute {
  date: string
  courier_id?: string | null
  stops: DeliveryRouteStop[]
  not_placed: DeliveryRouteStop[]
  return_km: number
  total_km: number
}

export interface DeliveryRouteDistances {
  route: DeliveryRoute
  // Orders that got the route's km; kept already had km or are paid.
  filled: string[]
  kept: string[]
}
