import { describe, it, expect } from 'vitest'
import { previewSalePrice, salePriceWarnings } from '../salePrice'

describe('previewSalePrice', () => {
  it('takes an amount off the regular price', () => {
    expect(previewSalePrice(1199, { discount_type: 'fixed_amount', discount_value: 599 })).toBe(600)
  })

  it('sets the sale price itself, capped at the regular price', () => {
    expect(previewSalePrice(1199, { discount_type: 'fixed_price', discount_value: 599 })).toBe(599)
    expect(previewSalePrice(1199, { discount_type: 'fixed_price', discount_value: 1500 })).toBe(1199)
  })

  it('takes a percentage (basis points) off, rounding the discount down', () => {
    expect(previewSalePrice(1199, { discount_type: 'percentage', discount_value: 2500 })).toBe(900)
  })

  it('never goes below one cent', () => {
    expect(previewSalePrice(1199, { discount_type: 'fixed_amount', discount_value: 5000 })).toBe(1)
  })
})

describe('salePriceWarnings', () => {
  it('warns when the sale price is below the cost price', () => {
    expect(salePriceWarnings({ regular: 1199, sale: 400, cost: 450 })).toContain('belowCost')
    expect(salePriceWarnings({ regular: 1199, sale: 700, cost: 450 })).not.toContain('belowCost')
  })

  it('warns when the sale price is less than half the regular price', () => {
    expect(salePriceWarnings({ regular: 1199, sale: 599, cost: null })).toEqual(['deepCut'])
    expect(salePriceWarnings({ regular: 1200, sale: 600, cost: null })).toEqual([])
  })

  it('warns when an amount off leaves nothing', () => {
    expect(salePriceWarnings({ regular: 1199, sale: 1, cost: null, amountOff: 1199 })).toContain('nothingLeft')
    expect(salePriceWarnings({ regular: 1199, sale: 1, cost: null, amountOff: 1198 })).not.toContain('nothingLeft')
  })

  it('stays quiet without a cost price', () => {
    expect(salePriceWarnings({ regular: 1199, sale: 1000, cost: null })).toEqual([])
  })
})
