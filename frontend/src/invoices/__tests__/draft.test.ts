import { describe, expect, it } from 'vitest'
import { draftFrom, isCopied, toInput } from '../draft'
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
