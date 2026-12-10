import { describe, expect, it } from 'vitest'
import { sourcePath } from '../posting'

describe('sourcePath', () => {
  it('opens the order of a sales order problem', () => {
    expect(sourcePath('sales_order', 'o 1')).toBe('/sales-orders/o%201')
  })
})
