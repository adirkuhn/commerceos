import type { SalesOrder } from '../oms/types'

export function orderNumber(order: SalesOrder): string {
  return order.number || order.external_order_id
}

// shippedMidPacking: a packing-queue order that already left -- the carrier
// scanned it while its packing was open with changes waiting (#337). The
// queue keeps it until that packing is finished.
export function shippedMidPacking(order: SalesOrder): boolean {
  return order.status === 'shipped' || order.status === 'completed'
}
