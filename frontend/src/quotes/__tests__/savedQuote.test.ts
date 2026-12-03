import { describe, it, expect } from 'vitest'
import { buildQuoteInput, convertPrice, freeLinesOf, isSameQuote, notSavableYet, savedQuoteInput, savedQuoteParams, savedQuotePath, type QuoteDetails } from '../savedQuote'
import type { PriceListRow } from '../../pricelist/types'
import type { SavedQuote } from '../types'

const row = (sku: string, price: number, sale: number | null = null): PriceListRow => ({
  product_id: `p-${sku}`, product_name: sku, variant_name: '', sku_id: sku, sku_code: sku, unit_type: 'unit',
  currency_code: 'EUR', price_minor_units: price, sale_price_minor_units: sale, cost_price_minor_units: 100,
  available_quantity: 10, tax_rate_basis_points: 900, target_markup_basis_points: 0,
})

const saved: SavedQuote = {
  id: 'q-1', number: 7, reference: 'Q-0007', reference_text: 'Sabor', quote_date: '2026-11-01', valid_until: '2026-11-15', prices_include_tax: true, layout_id: null, customer: { id: 'c-1', name: 'Ana', email: '' }, currency_code: 'EUR', discount_basis_points: 1250,
  line_count: 2, total_minor_units: 0, sent_at: null, status: 'final', created_at: '', updated_at: '',
  lines: [
    { product_id: 'p-a', sku_id: 'a', quantity: 10, unit_price_minor_units: 875, line_total_minor_units: 8750 },
    { product_id: 'p-b', sku_id: 'b', quantity: 0, unit_price_minor_units: 1200, line_total_minor_units: 0 },
  ],
}

describe('savedQuoteParams', () => {
  it('opens a saved quote with its stored prices and discount', () => {
    expect(savedQuoteParams(saved)).toEqual({ discount: '12.5', lines: 'p-a.a.10.875,p-b.b.0.1200' })
  })

  it('leaves a zero discount and no lines out of the URL', () => {
    expect(savedQuoteParams({ ...saved, discount_basis_points: 0, lines: [] })).toEqual({})
  })
})

const details = (over: Partial<QuoteDetails> = {}): QuoteDetails => ({
  referenceText: '  Sabor ', customerId: 'c-1', quoteDate: '2026-11-01', validUntil: '2026-11-15', pricesIncludeTax: true, ...over,
})

describe('convertPrice', () => {
  it('moves a price between incl. and excl. VAT at its rate', () => {
    expect(convertPrice(1210, 2100, true, false)).toBe(1000)
    expect(convertPrice(1000, 2100, false, true)).toBe(1210)
    expect(convertPrice(1000, 900, true, true)).toBe(1000)
  })
})

describe('buildQuoteInput', () => {
  it('stores each line at its shown price: typed, else the discounted (sale) price', () => {
    const rows = new Map([['a', row('a', 1000)], ['b', row('b', 2000, 1600)]])
    const input = buildQuoteInput(details(), 25, [
      { productId: 'p-a', skuId: 'a', quantity: 3, unitPrice: 999 },
      { productId: 'p-b', skuId: 'b', quantity: 2 },
    ], rows, true)

    expect(input).toEqual({
      reference_text: 'Sabor', customer_id: 'c-1', quote_date: '2026-11-01', valid_until: '2026-11-15', prices_include_tax: true,
      discount_basis_points: 2500, currency_code: 'EUR', layout_id: null,
      lines: [
        { product_id: 'p-a', sku_id: 'a', quantity: 3, unit_price_minor_units: 999 },
        { product_id: 'p-b', sku_id: 'b', quantity: 2, unit_price_minor_units: 1200 },
      ],
    })
  })

  it('turns a list price into the quote\'s VAT mode; a typed price stays as typed', () => {
    const rows = new Map([['b', row('b', 1090)]])
    const input = buildQuoteInput(details({ pricesIncludeTax: false, validUntil: '' }), 0, [
      { productId: 'p-b', skuId: 'b', quantity: 1 },
    ], rows, true)

    expect(input.lines[0].unit_price_minor_units).toBe(1000)
    expect(input.valid_until).toBeNull()
  })

  it('keeps a line whose product is gone only when its price is known', () => {
    const input = buildQuoteInput(details(), 0, [
      { productId: 'p-gone', skuId: 'gone', quantity: 1, unitPrice: 500 },
      { productId: 'p-unknown', skuId: 'unknown', quantity: 1 },
    ], new Map(), true, 'EUR')

    expect(input.lines.map(l => l.sku_id)).toEqual(['gone'])
    expect(input.currency_code).toBe('EUR')
  })

  it('an empty quote has no currency', () => {
    expect(buildQuoteInput(details(), 0, [], new Map(), true).currency_code).toBeUndefined()
  })
})

describe('isSameQuote', () => {
  it('is the saved quote until a detail, the discount, a quantity or a price changes', () => {
    const asSaved = savedQuoteInput(saved)
    expect(isSameQuote(asSaved, savedQuoteInput(saved))).toBe(true)
    expect(isSameQuote({ ...asSaved, currency_code: undefined }, asSaved)).toBe(true)
    expect(isSameQuote({ ...asSaved, reference_text: 'Other' }, asSaved)).toBe(false)
    expect(isSameQuote({ ...asSaved, valid_until: null }, asSaved)).toBe(false)
    expect(isSameQuote({ ...asSaved, prices_include_tax: false }, asSaved)).toBe(false)
    expect(isSameQuote({ ...asSaved, customer_id: null }, asSaved)).toBe(false)
    expect(isSameQuote({ ...asSaved, discount_basis_points: 0 }, asSaved)).toBe(false)
    expect(isSameQuote({ ...asSaved, lines: [{ ...asSaved.lines[0], quantity: 11 }, asSaved.lines[1]] }, asSaved)).toBe(false)
  })
})

describe('savedQuotePath', () => {
  it('opens the quote at /quotes/<id> with its lines and discount', () => {
    expect(decodeURIComponent(savedQuotePath(saved))).toBe('/quotes/q-1?discount=12.5&lines=p-a.a.10.875,p-b.b.0.1200')
    expect(savedQuotePath({ ...saved, discount_basis_points: 0, lines: [] })).toBe('/quotes/q-1')
  })
})

describe('free lines', () => {
  const withFree: SavedQuote = {
    ...saved,
    lines: [...saved.lines, { product_id: '', sku_id: '', description: 'Installation', vat_code_id: 'vat-21', quantity: 1, unit_price_minor_units: 5000, line_total_minor_units: 5000 }],
  }

  it('stay out of the URL and come back as the editor\'s free lines', () => {
    expect(savedQuoteParams(withFree).lines).toBe('p-a.a.10.875,p-b.b.0.1200')
    expect(freeLinesOf(withFree)).toEqual([{ key: expect.any(String), description: 'Installation', quantity: 1, unitPrice: 5000, vatCodeId: 'vat-21', ledgerAccountId: null }])
  })

  it('are saved after the product lines, with their description and VAT code', () => {
    const input = buildQuoteInput(details(), 0, [], new Map(), true, 'EUR',
      [{ key: 'f1', description: ' Installation ', quantity: 1, unitPrice: 5000, vatCodeId: 'vat-21', ledgerAccountId: null }])
    expect(input.lines).toEqual([{ description: 'Installation', vat_code_id: 'vat-21', quantity: 1, unit_price_minor_units: 5000 }])
    expect(input.currency_code).toBe('EUR')
  })

  it('a changed free line is an unsaved change', () => {
    const asSaved = savedQuoteInput(withFree)
    expect(isSameQuote(asSaved, savedQuoteInput(withFree))).toBe(true)
    const changed = { ...asSaved, lines: asSaved.lines.map(l => l.description ? { ...l, description: 'Travel' } : l) }
    expect(isSameQuote(changed, asSaved)).toBe(false)
  })
})

describe('notSavableYet', () => {
  const rows = new Map([['s-1', row('s-1', 1000)]])
  const free = (patch: Partial<{ description: string; vatCodeId: string | null }>) => ({ key: 'f', description: 'Installation', quantity: 1, unitPrice: 100, vatCodeId: 'v-1', ...patch })

  it('is null when every line can be saved', () => {
    expect(notSavableYet([{ productId: 'p-1', skuId: 's-1', quantity: 1 }], rows, [free({})])).toBeNull()
  })

  it('waits for a product price that is not loaded yet', () => {
    expect(notSavableYet([{ productId: 'p-2', skuId: 's-2', quantity: 1 }], rows, [])).toBe('pricesLoading')
    expect(notSavableYet([{ productId: 'p-2', skuId: 's-2', quantity: 1, unitPrice: 500 }], rows, []), 'a typed price is known').toBeNull()
  })

  it('waits for a free line to have a description and a VAT code', () => {
    expect(notSavableYet([], rows, [free({ description: '  ' })])).toBe('freeLineIncomplete')
    expect(notSavableYet([], rows, [free({ vatCodeId: null })])).toBe('freeLineIncomplete')
  })
})

describe('a line\'s own VAT code and category', () => {
  const withOwn: SavedQuote = {
    ...saved,
    lines: [
      { product_id: 'p-a', sku_id: 'a', vat_code_id: 'v21', ledger_account_id: 'acc-1', quantity: 1, unit_price_minor_units: 875, line_total_minor_units: 875 },
      { product_id: '', sku_id: '', description: 'Delivery', vat_code_id: 'v9', ledger_account_id: 'acc-2', quantity: 1, unit_price_minor_units: 500, line_total_minor_units: 500 },
    ],
  }

  it('travel through the URL and the editor and are saved', () => {
    expect(savedQuoteParams(withOwn).lines).toBe('p-a.a.1.875;v=v21;c=acc-1')
    const free = freeLinesOf(withOwn)
    expect(free[0].ledgerAccountId).toBe('acc-2')
    const input = buildQuoteInput(details(), 0, [{ productId: 'p-a', skuId: 'a', quantity: 1, unitPrice: 875, vatCodeId: 'v21', ledgerAccountId: 'acc-1' }],
      new Map([['a', row('a', 875)]]), true, 'EUR', free)
    expect(input.lines[0]).toEqual({ product_id: 'p-a', sku_id: 'a', quantity: 1, unit_price_minor_units: 875, vat_code_id: 'v21', ledger_account_id: 'acc-1' })
    expect(input.lines[1]).toMatchObject({ description: 'Delivery', vat_code_id: 'v9', ledger_account_id: 'acc-2' })
  })

  it('a changed category is an unsaved change', () => {
    const changed = { ...withOwn, lines: [{ ...withOwn.lines[0], ledger_account_id: 'acc-3' }, withOwn.lines[1]] }
    expect(isSameQuote(savedQuoteInput(withOwn), savedQuoteInput(withOwn))).toBe(true)
    expect(isSameQuote(savedQuoteInput(withOwn), savedQuoteInput(changed))).toBe(false)
  })
})
