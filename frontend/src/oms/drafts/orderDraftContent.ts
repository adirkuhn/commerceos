import type { PriceListRow } from '../../pricelist/types'
import { toLocalInput } from '../create/editDraft'
import { toCreateInput, type DraftLine, type OrderDraft, type PricingContext } from '../create/orderDraft'
import type { Address, CreateSalesOrderInput, CreateSalesOrderLineItemInput } from '../types'

// The new-order form saved as a draft order and opened again. The content
// is the form in the shape creating the order takes (toCreateInput), so
// the list can show who it is for and what it comes to; opening it looks
// each product up again for its current VAT rate and stock.

type Ctx = PricingContext

/** The form as a draft's content; a half-typed date is left out. */
export function toDraftContent(d: OrderDraft, ctx: Ctx): Partial<CreateSalesOrderInput> {
  const valid = d.occurredAt !== '' && !Number.isNaN(new Date(d.occurredAt).getTime())
  const content: Partial<CreateSalesOrderInput> = toCreateInput({ ...d, occurredAt: valid ? d.occurredAt : new Date(0).toISOString() }, ctx)
  if (!valid) delete content.occurred_at
  if (d.fee === 0 && d.feeLabel.trim()) content.fee_label = d.feeLabel.trim()
  return content
}

const nowLocal = () => toLocalInput(new Date().toISOString())

// The rate a line was priced at, from its own totals.
function pricedRate(li: CreateSalesOrderLineItemInput): number {
  const tax = li.total_tax_minor_units ?? 0
  const total = li.total_minor_units ?? 0
  const net = li.total_includes_tax ? total - tax : total
  return net > 0 && tax > 0 ? Math.round((tax * 10000) / net) : 0
}

const hasAny = (a?: Address) => !!a && Object.values(a).some(v => typeof v === 'string' && v.trim() !== '')

/** A draft's content as the form; rows are the price list by SKU id. */
export function draftFromContent(c: Partial<CreateSalesOrderInput>, rows: ReadonlyMap<string, PriceListRow>): OrderDraft {
  const lines: DraftLine[] = (c.line_items ?? []).map((li, i) => {
    if (li.free_line || !li.sku_id) {
      return {
        key: `draft-${i}`, skuId: '', label: li.name ?? '', skuCode: '', quantity: li.quantity, unitPrice: li.price_minor_units,
        taxRateBasisPoints: pricedRate(li), vatMissing: false, available: Number.POSITIVE_INFINITY, free: true, vatCodeId: li.vat_code_id ?? null,
        ledgerAccountId: li.ledger_account_id ?? null,
      }
    }
    const row = rows.get(li.sku_id)
    const productRate = row ? row.tax_rate_basis_points : pricedRate(li)
    return {
      key: `draft-${i}`, skuId: li.sku_id, label: li.name ?? row?.product_name ?? '', skuCode: li.sku_code ?? row?.sku_code ?? '',
      quantity: li.quantity, unitPrice: li.price_minor_units,
      // A code picked on the line was saved with it, priced at its rate.
      taxRateBasisPoints: li.vat_code_id ? pricedRate(li) : productRate, productRateBasisPoints: productRate,
      ...(li.vat_code_id && { vatCodeId: li.vat_code_id }), ledgerAccountId: li.ledger_account_id ?? null,
      vatMissing: row?.tax_rate_configured === false, available: row?.available_quantity ?? 0,
    }
  })
  const billing = c.billing ?? {}
  const same = !hasAny(c.shipping) || JSON.stringify(c.shipping) === JSON.stringify(billing)
  return {
    warehouseId: c.warehouse_id ?? '', status: c.status ?? 'processing',
    occurredAt: c.occurred_at ? toLocalInput(c.occurred_at) : nowLocal(), number: c.number ?? '', note: c.customer_note ?? '',
    customerId: c.customer_id ?? null, billing, shipping: same ? {} : (c.shipping ?? {}), shippingSameAsBilling: same, lines,
    shipping_cost: c.shipping_total_minor_units ?? 0, feeLabel: c.fee_label ?? '', fee: c.fee_total_minor_units ?? 0,
    customerReference: c.customer_reference ?? '', pricesIncludeTax: c.line_items?.[0]?.total_includes_tax, layoutId: c.layout_id ?? null,
  }
}
