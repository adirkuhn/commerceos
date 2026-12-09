import { describe, it, expect } from 'vitest'
import { computeTaxPreview, resolveSkuVatCode } from '../skuTax'
import type { VatCode } from '../../bookkeeping/types'

const code = (id: string, rate_basis_points: number, is_default = false): VatCode =>
  ({ id, key: '', name: `${rate_basis_points / 100}% btw`, kind: 'sales', rate_basis_points, boxes: [], active: true, position: 0, is_default })
const codes = [code('high', 2100, true), code('low', 900)]

describe('resolveSkuVatCode', () => {
  it("uses the SKU's own VAT code", () => {
    expect(resolveSkuVatCode(codes, 'low')?.rate_basis_points).toBe(900)
  })

  it('falls back to the default code when the SKU has none', () => {
    expect(resolveSkuVatCode(codes, null)?.id).toBe('high')
  })

  it('is undefined for an unknown code or without a default', () => {
    expect(resolveSkuVatCode(codes, 'gone')).toBeUndefined()
    expect(resolveSkuVatCode([codes[1]], null)).toBeUndefined()
  })
})

describe('computeTaxPreview', () => {
  it('treats the price as tax-inclusive when prices include tax', () => {
    expect(computeTaxPreview(1210, code('high', 2100), true)).toEqual({ exclusive: 10, inclusive: 12.1, ratePercent: '21.00', name: '21% btw' })
  })

  it('treats the price as tax-exclusive otherwise', () => {
    expect(computeTaxPreview(1000, code('high', 2100), false)).toEqual({ exclusive: 10, inclusive: 12.1, ratePercent: '21.00', name: '21% btw' })
  })

  it('is null without a code or a price', () => {
    expect(computeTaxPreview(null, code('high', 2100), true)).toBeNull()
    expect(computeTaxPreview(1000, undefined, true)).toBeNull()
  })
})
