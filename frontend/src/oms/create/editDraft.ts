import type { PriceListRow } from '../../pricelist/types'
import type { Address, EditSalesOrderInput, SalesOrder, SalesOrderDetail, SalesOrderLineItem, SalesOrderStatus } from '../types'
import { toCreateInput, type DraftLine, type OrderDraft, type PricingContext } from './orderDraft'

// Editing an existing order in the new-order form: the backend's
// SalesOrder.Editable rule, the order turned back into a draft, and the
// draft sent as PUT /sales-orders/{id}.

const EDITABLE_STATUSES: SalesOrderStatus[] = ['pending', 'awaiting_payment', 'processing', 'on-hold']
// Statuses whose stock the order already took (backend ReducesStock),
// before shipping.
const HOLDS_STOCK: SalesOrderStatus[] = ['awaiting_payment', 'processing', 'on-hold']

/** A manual order can be edited until it is fulfilled or shipped. */
export function canEditOrder(o: SalesOrder): boolean {
  return o.source === 'manual' && !o.fulfilled && EDITABLE_STATUSES.includes(o.status)
}

/** datetime-local input value for an ISO time, in the browser's zone. */
export function toLocalInput(iso: string): string {
  const d = new Date(iso)
  d.setMinutes(d.getMinutes() - d.getTimezoneOffset())
  return d.toISOString().slice(0, 16)
}

// The rate a line was sold at, from its own totals -- for a product the
// price list no longer has.
function soldRate(li: SalesOrderLineItem): number {
  const tax = li.total_tax_minor_units
  const net = li.total_includes_tax ? li.total_minor_units - tax : li.total_minor_units
  return net > 0 && tax > 0 ? Math.round((tax * 10000) / net) : 0
}

const sameAddress = (a?: Address, b?: Address) => JSON.stringify(a ?? {}) === JSON.stringify(b ?? {})

/**
 * The order as the form's draft. Each line takes its product's current VAT
 * rate and stock from the price list (rows by SKU id); stock the order
 * itself holds counts as available to it, since editing gives it back.
 */
export function draftFromOrder(detail: SalesOrderDetail, rows: Map<string, PriceListRow>): OrderDraft {
  const o = detail.sales_order
  const held = HOLDS_STOCK.includes(o.status)
  const lines: DraftLine[] = detail.line_items.filter(li => li.sku_id || li.free_line).map(li => {
    if (li.free_line) {
      return {
        key: `line-${li.id}`, skuId: '', label: li.name, skuCode: '', quantity: li.quantity, unitPrice: li.price_minor_units,
        taxRateBasisPoints: soldRate(li), vatMissing: false, available: Number.POSITIVE_INFINITY, free: true, vatCodeId: li.vat_code_id ?? null,
        ledgerAccountId: li.ledger_account_id ?? null,
      }
    }
    const row = rows.get(li.sku_id!)
    const productRate = row ? row.tax_rate_basis_points : soldRate(li)
    // Sold under a code at another rate than the product's: a code picked
    // on the line, which stays.
    const own = !!li.vat_code_id && soldRate(li) !== productRate
    return {
      key: `line-${li.id}`, skuId: li.sku_id!, label: li.name, skuCode: li.sku_code, quantity: li.quantity, unitPrice: li.price_minor_units,
      taxRateBasisPoints: own ? soldRate(li) : productRate, productRateBasisPoints: productRate,
      ...(own && { vatCodeId: li.vat_code_id }), ledgerAccountId: li.ledger_account_id ?? null,
      vatMissing: row?.tax_rate_configured === false,
      available: (row?.available_quantity ?? 0) + (held ? li.quantity : 0),
    }
  })
  const billing = o.billing ?? {}
  const same = sameAddress(o.shipping, billing) || !Object.values(o.shipping ?? {}).some(Boolean)
  return {
    warehouseId: o.warehouse_id ?? '', status: o.status, occurredAt: toLocalInput(o.occurred_at), number: o.number ?? '',
    note: o.customer_note ?? '', customerId: o.customer_id ?? null, billing, shipping: same ? {} : (o.shipping ?? {}),
    shippingSameAsBilling: same, lines, shipping_cost: o.shipping_total_minor_units ?? 0,
    feeLabel: o.fee_label ?? '', fee: o.fee_total_minor_units ?? 0, customerReference: o.customer_reference ?? '',
    // The lines say how the order was priced.
    pricesIncludeTax: detail.line_items[0]?.total_includes_tax,
  }
}

/** The draft as PUT /sales-orders/{id} takes it -- status and currency stay as they are. */
export function toEditInput(d: OrderDraft, ctx: PricingContext): EditSalesOrderInput {
  // eslint-disable-next-line @typescript-eslint/no-unused-vars
  const { status, currency_code, layout_id, ...rest } = toCreateInput(d, ctx)
  return {
    ...rest, number: rest.number ?? null, customer_id: rest.customer_id ?? null, customer_reference: rest.customer_reference ?? null,
    fee_label: d.feeLabel.trim(), fee_total_minor_units: d.fee, charge_lines: null,
  }
}
