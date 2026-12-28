import { describe, it, expect } from 'vitest'
import { addedAs, exactCandidate, priceMinorOf, priceText, sellingPrice } from '../addItemPrice'
import type { SKUCandidate } from '../../pms/searchCandidates'
import type { SKU } from '../../pms/types'

const today = new Date(2026, 11, 28)

describe('sellingPrice', () => {
  it('is the sale price while the sale runs, else the price', () => {
    expect(sellingPrice({ price_minor_units: 399 }, today)).toBe(399)
    expect(sellingPrice({ price_minor_units: 399, sale_price_minor_units: 299 }, today)).toBe(299)
    expect(sellingPrice({ price_minor_units: 399, sale_price_minor_units: 299, sale_end_date: '2026-12-28' }, today)).toBe(299)
    expect(sellingPrice({ price_minor_units: 399, sale_price_minor_units: 299, sale_end_date: '2026-12-27T00:00:00Z' }, today)).toBe(399)
  })
})

describe('price field', () => {
  it('shows and reads prices', () => {
    expect(priceText(799)).toBe('7.99')
    expect(priceMinorOf('7.99')).toBe(799)
    expect(priceMinorOf('7,5')).toBe(750)
    expect(priceMinorOf('')).toBe(0)
    expect(priceMinorOf('abc')).toBeNaN()
  })
})

describe('addedAs', () => {
  it('a new item at 0 is a freebie', () => {
    expect(addedAs(false, 0)).toEqual({ freebie: true, priceMinorUnits: undefined })
    expect(addedAs(false, 799)).toEqual({ freebie: false, priceMinorUnits: 799 })
    expect(addedAs(true, 799)).toEqual({ freebie: true, priceMinorUnits: undefined })
  })
})

describe('exactCandidate', () => {
  const c = (code: string, barcode = ''): SKUCandidate => ({ sku: { id: code, sku_code: code, barcode } as SKU, productId: 'p', productName: code })
  it('picks the one candidate the code names exactly', () => {
    expect(exactCandidate('jam-1', [c('JAM-1'), c('JAM-10')])?.sku.id).toBe('JAM-1')
    expect(exactCandidate('8712', [c('JAM-1', '8712'), c('JAM-2')])?.sku.id).toBe('JAM-1')
    expect(exactCandidate('JAM', [c('JAM-1'), c('JAM-2')])).toBeNull()
  })
})
