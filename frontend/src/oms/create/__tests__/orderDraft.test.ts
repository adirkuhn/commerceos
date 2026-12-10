import { describe, it, expect } from 'vitest'
import { addFreeLine, addLine, draftTotals, followGoods, pricesIncludeTax, priceLine, toCreateInput, type DraftLine, type OrderDraft } from '../orderDraft'
import type { PriceListRow } from '../../../pricelist/types'

const row = (over: Partial<PriceListRow> = {}): PriceListRow => ({
  product_id: 'p-1', product_name: 'Feijão', variant_name: '', sku_id: 's-1', sku_code: 'FEI-1', unit_type: 'unit',
  currency_code: 'EUR', price_minor_units: 1210, sale_price_minor_units: null, cost_price_minor_units: 500,
  available_quantity: 40, earliest_expiry: null, tax_rate_basis_points: 2100, target_markup_basis_points: 0, ...over,
})

describe('priceLine (same split as backend oms.PriceLine)', () => {
  it('takes VAT out of inclusive prices', () => {
    expect(priceLine(10, 1210, 2100, true)).toEqual({ total: 12100, tax: 2100 })
  })
  it('adds VAT on top of exclusive prices, rounded half up', () => {
    expect(priceLine(3, 999, 900, false)).toEqual({ total: 2997, tax: 270 })
  })
  it('no rate, no VAT', () => {
    expect(priceLine(1, 500, 0, true)).toEqual({ total: 500, tax: 0 })
  })
})

describe('pricesIncludeTax', () => {
  it('reads the setting, and a never-saved shop as tax-inclusive (the default)', () => {
    expect(pricesIncludeTax({ tenant_id: 't', prices_include_tax: false })).toBe(false)
    expect(pricesIncludeTax({ tenant_id: 't', prices_include_tax: true })).toBe(true)
    expect(pricesIncludeTax({ tenant_id: '', prices_include_tax: false })).toBe(true)
    expect(pricesIncludeTax(null)).toBe(true)
  })
})

describe('addLine', () => {
  it('flags a product whose VAT rate is not configured', () => {
    expect(addLine([], row({ tax_rate_configured: false }))[0].vatMissing).toBe(true)
    expect(addLine([], row({ tax_rate_configured: true }))[0].vatMissing).toBe(false)
  })

  it('adds a product at its sale price when one runs, else the regular price', () => {
    const lines = addLine([], row({ sale_price_minor_units: 990 }))
    expect(lines).toEqual([expect.objectContaining({ skuId: 's-1', label: 'Feijão', skuCode: 'FEI-1', quantity: 1, unitPrice: 990, taxRateBasisPoints: 2100, available: 40 })])
    expect(addLine([], row())[0].unitPrice).toBe(1210)
  })

  it('adding the same product again raises its quantity', () => {
    const once = addLine([], row())
    const twice = addLine(once, row())
    expect(twice).toHaveLength(1)
    expect(twice[0].quantity).toBe(2)
  })

  it('every line gets its own key, even after removals', () => {
    const a = addLine([], row())
    const b = addLine(a, row({ sku_id: 's-2' }))
    const removed = b.filter(l => l.skuId !== 's-1')
    const again = addLine(removed, row())
    expect(new Set(again.map(l => l.key)).size).toBe(again.length)
  })
})

const line = (over: Partial<DraftLine> = {}): DraftLine => ({
  key: 'k1', skuId: 's-1', label: 'Feijão', skuCode: 'FEI-1', quantity: 10, unitPrice: 1210, taxRateBasisPoints: 2100, vatMissing: false, available: 40, ...over,
})

describe('draftTotals', () => {
  it('inclusive prices: total is the sum of lines, shipping and fee; VAT is inside', () => {
    const t = draftTotals({ lines: [line(), line({ key: 'k2', skuId: 's-2', quantity: 2, unitPrice: 545, taxRateBasisPoints: 900 })],
      shipping: 695, fee: 2500, defaultRateBasisPoints: 2100, pricesIncludeTax: true })
    expect(t.subtotal).toBe(12100 + 1090)
    expect(t.lineTotals).toEqual([12100, 1090])
    // Shipping and fee follow the goods (net 10000 at 21%, 1000 at 9%):
    // shipping 632 incl. 110 + 63 incl. 5, fee 2273 incl. 394 + 227 incl. 19.
    expect(t.tax).toBe(2100 + 90 + 110 + 5 + 394 + 19)
    expect(t.total).toBe(12100 + 1090 + 695 + 2500)
    expect(t.byRate).toEqual([
      { rate_basis_points: 2100, net_minor: 10000 + 522 + 1879, vat_minor: 2100 + 110 + 394 },
      { rate_basis_points: 900, net_minor: 1000 + 58 + 208, vat_minor: 90 + 5 + 19 },
    ])
    expect(t.net).toBe(t.total - t.tax)
  })

  it('with no goods yet, shipping is at the default rate', () => {
    const t = draftTotals({ lines: [], shipping: 605, fee: 0, defaultRateBasisPoints: 2100, pricesIncludeTax: true })
    expect(t.tax).toBe(105)
  })

  it('exclusive prices: VAT comes on top of everything', () => {
    const t = draftTotals({ lines: [line({ unitPrice: 1000 })], shipping: 500, fee: 0, defaultRateBasisPoints: 2100, pricesIncludeTax: false })
    expect(t.subtotal).toBe(10000)
    expect(t.tax).toBe(2100 + 105)
    expect(t.total).toBe(10000 + 500 + 2205)
    expect(t.byRate).toEqual([{ rate_basis_points: 2100, net_minor: 10500, vat_minor: 2205 }])
    expect(t.net).toBe(10500)
  })
})

describe('followGoods', () => {
  it('splits by the goods net per rate, the rest to the largest, a negative amount mirrored', () => {
    const goods = [{ rate: 900, net: 3000 }, { rate: 2100, net: 1000 }, { rate: 900, net: 0 }]
    expect(followGoods(goods, 495, 2100)).toEqual([{ rate: 900, amount: 372 }, { rate: 2100, amount: 123 }])
    expect(followGoods(goods, -495, 2100)).toEqual([{ rate: 900, amount: -372 }, { rate: 2100, amount: -123 }])
    expect(followGoods(goods, 0, 2100)).toEqual([])
  })
})

describe('toCreateInput', () => {
  it('sends lines with their split, totals, shipping, fee, customer and number', () => {
    const draft: OrderDraft = {
      warehouseId: 'wh-1', status: 'processing', occurredAt: '2026-10-24T10:00', number: ' B2B-1 ', note: 'Back door',
      customerId: 'c-1', billing: { first_name: 'Ana', city: 'Utrecht' }, shipping: {}, shippingSameAsBilling: true,
      lines: [line()], shipping_cost: 695, feeLabel: 'Pallet', fee: 2500, customerReference: ' PO-7 ',
    }
    const input = toCreateInput(draft, { currency: 'EUR', defaultRateBasisPoints: 2100, pricesIncludeTax: true })
    expect(input).toMatchObject({
      warehouse_id: 'wh-1', status: 'processing', number: 'B2B-1', customer_note: 'Back door', customer_reference: 'PO-7', customer_id: 'c-1', currency_code: 'EUR',
      billing: { first_name: 'Ana', city: 'Utrecht' }, shipping: { first_name: 'Ana', city: 'Utrecht' },
      shipping_total_minor_units: 695, fee_label: 'Pallet', fee_total_minor_units: 2500,
      total_minor_units: 12100 + 695 + 2500, tax_total_minor_units: 2100 + 121 + 434,
      line_items: [{ sku_id: 's-1', name: 'Feijão', sku_code: 'FEI-1', quantity: 10, price_minor_units: 1210,
        subtotal_minor_units: 12100, subtotal_tax_minor_units: 2100, total_minor_units: 12100, total_tax_minor_units: 2100,
        total_includes_tax: true }],
    })
    expect(input.occurred_at).toBe(new Date('2026-10-24T10:00').toISOString())
  })

  it('leaves out an empty fee and number', () => {
    const input = toCreateInput({
      warehouseId: 'wh-1', status: 'processing', occurredAt: '2026-10-24T10:00', number: '', note: '', customerId: null,
      billing: {}, shipping: { city: 'Delft' }, shippingSameAsBilling: false, lines: [line()], shipping_cost: 0, feeLabel: 'x', fee: 0, customerReference: '',
    }, { currency: 'EUR', defaultRateBasisPoints: 2100, pricesIncludeTax: true })
    expect(input.fee_label).toBeUndefined()
    expect(input.fee_total_minor_units).toBeUndefined()
    expect(input.number).toBeUndefined()
    expect(input.customer_id).toBeUndefined()
    expect(input.shipping).toEqual({ city: 'Delft' })
  })
})

describe('free lines', () => {
  it('starts at the default VAT code, billed under what is typed, never stocked', () => {
    const lines = addFreeLine([], { id: 'vat-21', rate_basis_points: 2100 })
    expect(lines).toHaveLength(1)
    expect(lines[0]).toMatchObject({ free: true, skuId: '', label: '', quantity: 1, unitPrice: 0, vatCodeId: 'vat-21', taxRateBasisPoints: 2100 })
    expect(lines[0].quantity > lines[0].available).toBe(false)
  })

  it('goes out as a free line with its VAT code and no SKU', () => {
    const free = { ...addFreeLine([], { id: 'vat-21', rate_basis_points: 2100 })[0], label: ' Installation ', unitPrice: 6050 }
    const input = toCreateInput({
      warehouseId: 'wh-1', status: 'processing', occurredAt: '2026-10-24T10:00', number: '', note: '', customerId: null,
      billing: {}, shipping: {}, shippingSameAsBilling: true, lines: [line(), free], shipping_cost: 0, feeLabel: '', fee: 0, customerReference: '',
    }, { currency: 'EUR', defaultRateBasisPoints: 2100, pricesIncludeTax: true })
    expect(input.line_items[1]).toEqual({
      free_line: true, vat_code_id: 'vat-21', name: 'Installation', quantity: 1, price_minor_units: 6050,
      subtotal_minor_units: 6050, subtotal_tax_minor_units: 1050, total_minor_units: 6050, total_tax_minor_units: 1050, total_includes_tax: true,
    })
    expect(input.line_items[0].sku_id).toBe('s-1')
  })
})

describe('a line\'s own VAT code and category', () => {
  const base = (lines: DraftLine[]): OrderDraft => ({
    warehouseId: 'wh-1', status: 'processing', occurredAt: '2026-10-24T10:00', number: '', note: '', customerId: null,
    billing: {}, shipping: {}, shippingSameAsBilling: true, lines, shipping_cost: 0, feeLabel: '', fee: 0, customerReference: '',
  })

  it('a product line keeps its product\'s rate until another code is picked', () => {
    expect(addLine([], row())[0]).toMatchObject({ taxRateBasisPoints: 2100, productRateBasisPoints: 2100 })
  })

  it('goes out with the code picked and the category, priced at the code\'s rate', () => {
    const input = toCreateInput(base([
      line({ vatCodeId: 'vat-9', taxRateBasisPoints: 900, productRateBasisPoints: 2100, ledgerAccountId: 'acc-1' }),
      { ...addFreeLine([], { id: 'vat-21', rate_basis_points: 2100 })[0], label: 'Delivery', unitPrice: 500, ledgerAccountId: 'acc-2' },
    ]), { currency: 'EUR', defaultRateBasisPoints: 2100, pricesIncludeTax: true })

    expect(input.line_items[0]).toMatchObject({ sku_id: 's-1', vat_code_id: 'vat-9', ledger_account_id: 'acc-1', total_tax_minor_units: 999 })
    expect(input.line_items[1]).toMatchObject({ free_line: true, ledger_account_id: 'acc-2' })
  })

  it('a product line at its product\'s VAT sends no code', () => {
    const input = toCreateInput(base([line()]), { currency: 'EUR', defaultRateBasisPoints: 2100, pricesIncludeTax: true })
    expect(input.line_items[0].vat_code_id).toBeUndefined()
    expect(input.line_items[0].ledger_account_id).toBeUndefined()
  })
})
