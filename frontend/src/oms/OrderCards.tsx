import { EntityHoverCard } from '../entities/EntityHoverCard'
import { EntityLink } from '../entities/EntityLink'
import { orderNumber } from '../packing/orderDisplay'
import { customerName } from './salesOrderDisplay'
import type { SalesOrder } from './types'

// The order's number with the order's hover card, no link: for rows that
// open the order themselves and for picking/packing screens, where a tap
// must not leave the session.
export function OrderNumberCard({ order }: { order: SalesOrder }) {
  return <EntityHoverCard type="order" id={order.id}>#{orderNumber(order)}</EntityHoverCard>
}

// The order's customer name with the customer's hover card (when the order
// is linked to a customer), no link -- see OrderNumberCard.
export function OrderCustomerCard({ order, unknownLabel }: { order: SalesOrder; unknownLabel?: string }) {
  return <EntityHoverCard type="customer" id={order.customer_id}>{customerName(order, unknownLabel)}</EntityHoverCard>
}

// The order's customer name as a link to the customer, with its hover
// card; plain text when the order has no linked customer.
export function OrderCustomerLink({ order, className }: { order: SalesOrder; className?: string }) {
  if (!order.customer_id) return <>{customerName(order)}</>
  return <EntityLink type="customer" id={order.customer_id} className={className}>{customerName(order)}</EntityLink>
}
