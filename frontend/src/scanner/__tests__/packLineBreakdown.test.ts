import { describe, it, expect } from 'vitest'
import { packLineBreakdown, packingChanges, settlesMoney } from '../packLineBreakdown'
import type { PackScan, PackScanSKU, PickingSessionLineItem } from '../types'

function scan(overrides: Partial<PackScan> = {}): PackScan {
  return {
    id: 'scan-1', session_id: 'pack-1', line_item_id: 'li-1', sku_id: 'sku-a', action_type: 'pack',
    quantity: 1, scanned_at: '2026-08-22T10:00:00Z', scanned_by: 'user-1',
    ...overrides,
  }
}

function line(overrides: Partial<PickingSessionLineItem> = {}): PickingSessionLineItem {
  return {
    id: 'li-1', sku_id: 'sku-a', name: 'Product A', sku_code: 'A-1', barcode: '', quantity: 2,
    price_minor_units: 500, total_minor_units: 1000, ...overrides,
  }
}

const productC: PackScanSKU = { sku_id: 'sku-c', sku_code: 'C-1', product_id: 'prod-c', product_name: 'Product C', featured_media_id: 'media-c' }
const productD: PackScanSKU = { sku_id: 'sku-d', sku_code: 'D-1', product_id: 'prod-d', product_name: 'Product D', featured_media_id: null }

describe('packLineBreakdown', () => {
  it('two scanned: all packed, nothing changed', () => {
    const b = packLineBreakdown(line(), [scan({ id: 's1' }), scan({ id: 's2' })], [])
    expect(b).toMatchObject({ ordered: 2, packed: 2, refunded: 0, replaced: 0, open: 0, done: true, changed: false })
  })

  it('two refunded: not packed, done, with the reason', () => {
    const b = packLineBreakdown(line(), [scan({ action_type: 'refund', quantity: 2, reason: 'No stock' })], [])
    expect(b).toMatchObject({ packed: 0, refunded: 2, open: 0, done: true, changed: true })
    expect(b.refunds).toEqual([{ scanId: 'scan-1', quantity: 2, reason: 'No stock' }])
  })

  it('two replaced by three of Product C: lists the replacement with its photo and SKU', () => {
    const b = packLineBreakdown(line(), [scan({ sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 2 })], [productC])
    expect(b).toMatchObject({ packed: 0, replaced: 2, open: 0, done: true, changed: true })
    expect(b.replacements).toEqual([
      { scanId: 'scan-1', skuId: 'sku-c', name: 'Product C', skuCode: 'C-1', productId: 'prod-c', mediaId: 'media-c', quantity: 3, covers: 2 },
    ])
  })

  it('a line replaced by several products lists each with its quantity', () => {
    const b = packLineBreakdown(line(), [
      scan({ id: 's1', sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 1 }),
      scan({ id: 's2', sku_id: 'sku-d', action_type: 'substitute', quantity: 1, original_quantity_covered: 1 }),
    ], [productC, productD])
    expect(b.replacements.map(r => [r.name, r.quantity])).toEqual([['Product C', 3], ['Product D', 1]])
    expect(b.replaced).toBe(2)
  })

  it('one scanned, one refunded', () => {
    const b = packLineBreakdown(line(), [scan({ id: 's1' }), scan({ id: 's2', action_type: 'refund', quantity: 1 })], [])
    expect(b).toMatchObject({ packed: 1, refunded: 1, open: 0, done: true, changed: true })
  })

  it('one scanned, one replaced', () => {
    const b = packLineBreakdown(line(), [scan({ id: 's1' }), scan({ id: 's2', sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 1 })], [productC])
    expect(b).toMatchObject({ packed: 1, replaced: 1, open: 0, done: true, changed: true })
  })

  it('one refunded, one still open: not finished', () => {
    const b = packLineBreakdown(line(), [scan({ action_type: 'refund', quantity: 1 })], [])
    expect(b).toMatchObject({ packed: 0, refunded: 1, open: 1, done: false, changed: true })
  })

  it('a replacement shipped without is missing, not replaced', () => {
    const b = packLineBreakdown(line(), [scan({ sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 2, shipped_without: true })], [productC])
    expect(b).toMatchObject({ replaced: 0, shippedWithout: 2, open: 2, done: false, changed: false })
    expect(b.replacements).toEqual([])
  })

  it('ignores other lines and extra items', () => {
    const b = packLineBreakdown(line(), [
      scan({ id: 's1', line_item_id: 'li-2', quantity: 2 }),
      scan({ id: 's2', line_item_id: null, action_type: 'freebie', quantity: 1 }),
    ], [])
    expect(b).toMatchObject({ packed: 0, open: 2, changed: false })
  })

  it('falls back to the SKU id when the SKU is unknown', () => {
    const b = packLineBreakdown(line(), [scan({ sku_id: 'sku-gone', action_type: 'substitute', quantity: 1, original_quantity_covered: 1 })], [])
    expect(b.replacements[0]).toMatchObject({ name: '', skuCode: '', productId: null, mediaId: null })
  })
})

describe('packingChanges', () => {
  it('lists nothing for an order packed as ordered', () => {
    const changes = packingChanges([line()], [scan({ id: 's1', quantity: 2 })], [])
    expect(changes).toEqual({ refunded: [], replaced: [], added: [], count: 0 })
  })

  it('lists refunded and replaced lines, and added items', () => {
    const changes = packingChanges(
      [line(), line({ id: 'li-2', name: 'Product B', sku_id: 'sku-b', quantity: 1 })],
      [
        scan({ id: 's1', action_type: 'refund', quantity: 2, reason: 'Damaged' }),
        scan({ id: 's2', line_item_id: 'li-2', sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 1 }),
        scan({ id: 's3', line_item_id: null, sku_id: 'sku-d', action_type: 'freebie', quantity: 1, reason: '' }),
        scan({ id: 's4', line_item_id: null, sku_id: 'sku-c', action_type: 'new_item', quantity: 2, reason: 'Extra jar', price_minor_units: 399 }),
      ],
      [productC, productD],
    )
    expect(changes.refunded).toEqual([{ lineItemId: 'li-1', name: 'Product A', quantity: 2, reasons: ['Damaged'] }])
    expect(changes.replaced).toHaveLength(1)
    expect(changes.replaced[0]).toMatchObject({ lineItemId: 'li-2', name: 'Product B', covers: 1 })
    expect(changes.replaced[0].replacements.map(r => r.name)).toEqual(['Product C'])
    expect(changes.added).toEqual([
      { scanId: 's3', kind: 'freebie', name: 'Product D', skuCode: 'D-1', quantity: 1, unitPriceMinor: 0 },
      { scanId: 's4', kind: 'new_item', name: 'Extra jar', skuCode: 'C-1', quantity: 2, unitPriceMinor: 399 },
    ])
    expect(changes.count).toBe(4)
  })

  // #335: the review shows what is paid back once refunds or priced items
  // are in the session -- a free item alone settles nothing.
  it('settlesMoney with a refund or an item added with a price', () => {
    const free = packingChanges([line()], [scan({ id: 's1', line_item_id: null, sku_id: 'sku-d', action_type: 'freebie', quantity: 1 })], [productD])
    expect(settlesMoney(free)).toBe(false)
    const priced = packingChanges([line()], [scan({ id: 's1', line_item_id: null, sku_id: 'sku-c', action_type: 'new_item', quantity: 1, price_minor_units: 799 })], [productC])
    expect(settlesMoney(priced)).toBe(true)
    const refunded = packingChanges([line()], [scan({ id: 's1', action_type: 'refund', quantity: 1 })], [])
    expect(settlesMoney(refunded)).toBe(true)
  })

  it('leaves out what was shipped without', () => {
    const changes = packingChanges([line()], [
      scan({ id: 's1', sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 2, shipped_without: true }),
      scan({ id: 's2', line_item_id: null, sku_id: 'sku-d', action_type: 'freebie', quantity: 1, shipped_without: true }),
    ], [productC, productD])
    expect(changes.count).toBe(0)
  })
})
