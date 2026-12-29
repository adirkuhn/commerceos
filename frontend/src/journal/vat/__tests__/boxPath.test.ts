import { describe, expect, it } from 'vitest'
import { boxPath, parseVatPath } from '../boxPath'

describe('boxPath', () => {
  it('names the page of a box, of the return or its correction', () => {
    expect(boxPath('p1', '1e')).toBe('/bookkeeping/vat/p1/boxes/1e')
    expect(boxPath('p1', '5b', true)).toBe('/bookkeeping/vat/p1/boxes/5b?correction=true')
  })
  it('reads a path back, an unknown box as the return', () => {
    expect(parseVatPath('p1/boxes/1e')).toEqual({ periodId: 'p1', box: '1e' })
    expect(parseVatPath('p1')).toEqual({ periodId: 'p1', box: null })
    expect(parseVatPath('p1/boxes/9z')).toEqual({ periodId: 'p1', box: null })
  })
})
