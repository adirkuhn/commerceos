import { describe, expect, it } from 'vitest'
import type { PriceListRow } from '../../../pricelist/types'
import type { OrderDraft } from '../../create/orderDraft'
import { draftFromContent, toDraftContent } from '../orderDraftContent'

const row = (over: Partial<PriceListRow> = {}): PriceListRow => ({
  product_id: 'p-1', product_name: 'Feijão', variant_name: '', sku_id: 's-1', sku_code: 'FEI-1', unit_type: 'unit',
  currency_code: 'EUR', price_minor_units: 1210, sale_price_minor_units: null, cost_price_minor_units: 500,
  available_quantity: 40, earliest_expiry: null, tax_rate_basis_points: 2100, target_markup_basis_points: 0, ...over,
})

const draft = (over: Partial<OrderDraft> = {}): OrderDraft => ({
  warehouseId: 'wh-1', status: 'processing', occurredAt: '2026-11-27T10:30', number: '', note: 'Ring twice', customerId: 'c-1',
  billing: { company: 'Example Shop B.V.', first_name: 'Jan', last_name: 'Voorbeeld', city: 'Utrecht' }, shipping: {}, shippingSameAsBilling: true,
  lines: [
    { key: 'a', skuId: 's-1', label: 'Feijão', skuCode: 'FEI-1', quantity: 2, unitPrice: 1210, taxRateBasisPoints: 2100, vatMissing: false, available: 40 },
    { key: 'b', skuId: '', label: 'Installation', skuCode: '', quantity: 1, unitPrice: 5000, taxRateBasisPoints: 900, vatMissing: false,
      available: Number.POSITIVE_INFINITY, free: true, vatCodeId: 'v9' },
  ],
  shipping_cost: 495, feeLabel: 'Packaging', fee: 100, customerReference: 'PO-7', pricesIncludeTax: true, ...over,
})
const ctx = { currency: 'EUR', defaultRateBasisPoints: 2100, pricesIncludeTax: true }

describe('toDraftContent', () => {
  it('is the order as creating it takes it, with totals for the list', () => {
    const c = toDraftContent(draft(), ctx)

    expect(c).toMatchObject({
      warehouse_id: 'wh-1', status: 'processing', currency_code: 'EUR', customer_id: 'c-1', customer_note: 'Ring twice', customer_reference: 'PO-7',
      billing: { company: 'Example Shop B.V.' }, shipping_total_minor_units: 495, fee_label: 'Packaging', fee_total_minor_units: 100,
    })
    expect(c.total_minor_units).toBe(2 * 1210 + 5000 + 495 + 100)
    expect(c.line_items).toHaveLength(2)
    expect(c.occurred_at).toBe(new Date('2026-11-27T10:30').toISOString())
  })

  it('keeps a half-typed date out rather than failing', () => {
    expect(toDraftContent(draft({ occurredAt: '' }), ctx).occurred_at).toBeUndefined()
  })

  it('keeps a free line still without a description', () => {
    const d = draft()
    d.lines[1] = { ...d.lines[1], label: '  ' }
    expect(toDraftContent(d, ctx).line_items![1]).toMatchObject({ free_line: true, name: '' })
  })
})

describe('draftFromContent', () => {
  it('opens the saved form as it was typed', () => {
    const d = draft()
    const back = draftFromContent(toDraftContent(d, ctx), new Map([['s-1', row()]]))

    expect(back).toMatchObject({
      warehouseId: 'wh-1', status: 'processing', occurredAt: '2026-11-27T10:30', note: 'Ring twice', customerId: 'c-1',
      billing: d.billing, shippingSameAsBilling: true, shipping_cost: 495, feeLabel: 'Packaging', fee: 100, customerReference: 'PO-7', pricesIncludeTax: true,
    })
    expect(back.lines).toHaveLength(2)
    expect(back.lines[0]).toMatchObject({ skuId: 's-1', label: 'Feijão', skuCode: 'FEI-1', quantity: 2, unitPrice: 1210, taxRateBasisPoints: 2100, available: 40 })
    expect(back.lines[1]).toMatchObject({ free: true, label: 'Installation', quantity: 1, unitPrice: 5000, vatCodeId: 'v9', taxRateBasisPoints: 900 })
  })

  it('reads an empty draft as an empty form', () => {
    const back = draftFromContent({}, new Map())

    expect(back).toMatchObject({ warehouseId: '', status: 'processing', number: '', note: '', customerId: null, lines: [], fee: 0, shipping_cost: 0, shippingSameAsBilling: true })
    expect(back.occurredAt).not.toBe('')
  })

  it('keeps a different shipping address', () => {
    const d = draft({ shippingSameAsBilling: false, shipping: { city: 'Delft' } })
    const back = draftFromContent(toDraftContent(d, ctx), new Map([['s-1', row()]]))

    expect(back.shippingSameAsBilling).toBe(false)
    expect(back.shipping).toEqual({ city: 'Delft' })
  })
})

describe('a chosen layout', () => {
  it('goes with the order and comes back with the draft', () => {
    const c = toDraftContent(draft({ layoutId: 'l-2' }), ctx)
    expect(c.layout_id).toBe('l-2')
    expect(draftFromContent(c, new Map()).layoutId).toBe('l-2')
    expect(toDraftContent(draft({ layoutId: null }), ctx).layout_id).toBeUndefined()
  })
})

describe('a line\'s own VAT code and category', () => {
  it('come back with the draft', () => {
    const d = draft()
    d.lines[0] = { ...d.lines[0], vatCodeId: 'v9', taxRateBasisPoints: 900, productRateBasisPoints: 2100, ledgerAccountId: 'acc-1' }
    d.lines[1] = { ...d.lines[1], ledgerAccountId: 'acc-2' }

    const back = draftFromContent(toDraftContent(d, ctx), new Map([['s-1', row()]]))

    expect(back.lines[0]).toMatchObject({ vatCodeId: 'v9', productRateBasisPoints: 2100, ledgerAccountId: 'acc-1' })
    const codes = [{ id: 'v9', rate_basis_points: 900 }]
    expect(toDraftContent(back, { ...ctx, codes }).line_items![0]).toEqual(toDraftContent(d, { ...ctx, codes }).line_items![0])
    expect(back.lines[1]).toMatchObject({ ledgerAccountId: 'acc-2' })
  })
})
