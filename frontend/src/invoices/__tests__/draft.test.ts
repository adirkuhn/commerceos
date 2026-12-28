import { describe, expect, it } from 'vitest'
import { draftFrom, isCopied, toInput, withPricesIncludingVAT } from '../draft'
import type { Invoice } from '../types'
import { invoice } from './fixtures'

// A draft made from an order: its lines carry the amounts they were
// charged (issue #116).
function copiedDraft(): Invoice {
  return {
    ...invoice(), status: 'draft', number: '',
    lines: [
      { id: 'l1', description: 'Product E', quantity_milli: 5000, unit_price_minor: 183, unit_price: '1.826', vat_code_id: 'v9', vat_rate_basis_points: 900,
        product_id: null, sku_id: null, ledger_account_id: null, amount_minor: 913, net_minor: 913, vat_minor: 82 },
      { id: 'l2', description: 'Typed', quantity_milli: 1000, unit_price_minor: 250, unit_price: '2.50', vat_code_id: 'v9', vat_rate_basis_points: 900,
        product_id: null, sku_id: null, ledger_account_id: null, amount_minor: 250, net_minor: null, vat_minor: null },
    ],
  }
}

describe('a draft with lines copied from an order', () => {
  it('shows the unit price with its decimals and sends the line back unchanged', () => {
    const d = draftFrom(copiedDraft(), 'en')
    expect(d.lines[0].unitPrice).toBe('1.826')
    expect(isCopied(d.lines[0])).toBe(true)
    expect(isCopied(d.lines[1])).toBe(false)
    const { input, errors } = toInput(d)
    expect(errors.lines).toEqual({})
    expect(input?.lines?.[0]).toMatchObject({ id: 'l1', quantity_milli: 5000, unit_price_minor: 183 })
    expect(input?.lines?.[1]).toMatchObject({ id: 'l2', unit_price_minor: 250 })
  })

  it('is worked out again once its quantity, price or VAT code is edited', () => {
    const d = draftFrom(copiedDraft(), 'en')
    expect(isCopied({ ...d.lines[0], quantity: '4' })).toBe(false)
    expect(isCopied({ ...d.lines[0], unitPrice: '2.00' })).toBe(false)
    expect(isCopied({ ...d.lines[0], vatCodeId: 'v21' })).toBe(false)
    expect(isCopied({ ...d.lines[0], description: 'Renamed' })).toBe(true)
    const { input } = toInput({ ...d, lines: [{ ...d.lines[0], unitPrice: '2.00' }] })
    expect(input?.lines?.[0].unit_price_minor).toBe(200)
  })
})

// #340: switching "prices include VAT" shows a copied line's unit price the
// other way and keeps it copied: its amounts stay, and it sends the price
// the server now holds.
describe('switching prices including VAT', () => {
  it('shows and sends the copied line price the other way, the line still copied', () => {
    const d = draftFrom(copiedDraft(), 'en')

    const on = withPricesIncludingVAT(d, true)
    expect(on.pricesIncludeTax).toBe(true)
    expect(on.lines[0].unitPrice).toBe('1.99')
    expect(isCopied(on.lines[0])).toBe(true)
    expect(toInput(on).input?.lines?.[0]).toMatchObject({ unit_price_minor: 199 })
    expect(on.lines[1].unitPrice).toBe('2.50')

    const off = withPricesIncludingVAT(on, false)
    expect(off.lines[0].unitPrice).toBe('1.826')
    expect(isCopied(off.lines[0])).toBe(true)
    expect(toInput(off).input?.lines?.[0]).toMatchObject({ unit_price_minor: 183 })
    expect(off.lines[0].copied).toMatchObject({ net: 913, vat: 82 })
  })

  it('leaves a copied line edited by hand as typed', () => {
    const d = draftFrom(copiedDraft(), 'en')
    d.lines[0] = { ...d.lines[0], unitPrice: '2.00' }

    expect(withPricesIncludingVAT(d, true).lines[0].unitPrice).toBe('2.00')
  })

  it('works a credit note line out the same, negative', () => {
    const inv = copiedDraft()
    inv.lines[0] = { ...inv.lines[0], quantity_milli: -5000, unit_price_minor: 183, net_minor: -913, vat_minor: -82 }
    const on = withPricesIncludingVAT(draftFrom(inv, 'en'), true)

    expect(on.lines[0].unitPrice).toBe('1.99')
    expect(on.lines[0].copied).toMatchObject({ net: -913, vat: -82 })
  })
})
