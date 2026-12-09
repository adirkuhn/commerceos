import { isOwnDelivery } from './localDelivery'
import { useDeliverySettings } from './useDeliverySettings'
import type { LocalDelivery } from './types'

interface OrderShipping {
  local_delivery?: LocalDelivery | null
  shipping_method?: string
}

// Whether the shop delivers this order itself -- every label flow asks
// this before offering a carrier label. False while there's no order.
export function useOwnDelivery(token: string, order: OrderShipping | null | undefined): boolean {
  const { settings } = useDeliverySettings(token)
  return order ? isOwnDelivery(order, settings.own_delivery_methods) : false
}
