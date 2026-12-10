import { useCallback } from 'react'
import { isOwnDelivery } from './localDelivery'
import { useDeliverySettings } from './useDeliverySettings'
import type { LocalDelivery } from './types'

interface OrderShipping {
  local_delivery?: LocalDelivery | null
  shipping_method?: string
}

// A check for many orders (a list): whether the shop delivers each itself.
// Never while the shop has the Deliveries module off.
export function useOwnDeliveryCheck(token: string): (order: OrderShipping) => boolean {
  const { settings, enabled } = useDeliverySettings(token)
  const methods = settings.own_delivery_methods
  return useCallback((order: OrderShipping) => enabled && isOwnDelivery(order, methods), [enabled, methods])
}

// Whether the shop delivers this order itself -- every label flow asks
// this before offering a carrier label. False while there's no order.
export function useOwnDelivery(token: string, order: OrderShipping | null | undefined): boolean {
  const check = useOwnDeliveryCheck(token)
  return order ? check(order) : false
}
