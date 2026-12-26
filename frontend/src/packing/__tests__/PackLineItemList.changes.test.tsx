// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { PackLineItemList } from '../PackLineItemList'
import { packedQuantityByLineItem } from '../../scanner/packingProgress'
import type { PackScan, PackScanSKU, PickingSessionLineItem } from '../../scanner/types'

vi.mock('../../pms/api', () => ({ listProductMedia: vi.fn().mockResolvedValue([]) }))

const lineA: PickingSessionLineItem = { id: 'li-1', sku_id: 'sku-a', name: 'Product A', sku_code: 'A-1', barcode: '', quantity: 2, price_minor_units: 100, total_minor_units: 200 }
const productC: PackScanSKU = { sku_id: 'sku-c', sku_code: 'C-1', product_id: 'prod-c', product_name: 'Product C', featured_media_id: null }
const productD: PackScanSKU = { sku_id: 'sku-d', sku_code: 'D-1', product_id: 'prod-d', product_name: 'Product D', featured_media_id: null }

function scan(overrides: Partial<PackScan>): PackScan {
  return { id: 's1', session_id: 'p1', line_item_id: 'li-1', sku_id: 'sku-a', action_type: 'pack', quantity: 1, scanned_at: '2026-08-22T10:00:00Z', scanned_by: 'u1', ...overrides }
}

function renderLine(scans: PackScan[], skus: PackScanSKU[] = []) {
  render(
    <PackLineItemList token="tok" sessionId="p1" lineItems={[lineA]} packedByLineItem={packedQuantityByLineItem(scans)}
      scans={scans} skus={skus} readOnly={false} onOpenLine={vi.fn()} />,
  )
  return screen.getByTestId('pack-line')
}

describe('PackLineItemList changes (admin)', () => {
  it('2 scanned: green and 2/2, as before', () => {
    const row = renderLine([scan({ id: 's1' }), scan({ id: 's2' })])
    expect(row).toHaveTextContent('2/2')
    expect(row.className).toContain('bg-green-50')
  })

  it('2 refunded: struck through, "do not pack", the reason, not green', () => {
    const row = renderLine([scan({ action_type: 'refund', quantity: 2, reason: 'Damaged jar' })])
    expect(within(row).getByText('Product A').closest('p')).toHaveClass('line-through')
    expect(row).toHaveTextContent('Refunded × 2 – do not pack')
    expect(row).toHaveTextContent('Reason: Damaged jar')
    expect(row.className).not.toContain('bg-green-50')
    expect(row).not.toHaveTextContent('2/2')
  })

  it('a line replaced by several products shows each with its quantity and SKU', () => {
    const row = renderLine([
      scan({ id: 's1', sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 1 }),
      scan({ id: 's2', sku_id: 'sku-d', action_type: 'substitute', quantity: 1, original_quantity_covered: 1 }),
    ], [productC, productD])
    expect(row).toHaveTextContent('Replaced by')
    const replacements = within(row).getAllByTestId('pack-replacement')
    expect(replacements.map(r => r.textContent)).toEqual(['3 × Product CC-1', '1 × Product DD-1'])
  })

  it('1 refunded, 1 still open: amber, to pack', () => {
    const row = renderLine([scan({ action_type: 'refund', quantity: 1 })])
    expect(row).toHaveTextContent('1 refunded·1 to pack')
    expect(row).toHaveTextContent('0/1')
    expect(row.className).toContain('bg-amber-50')
  })

  it('undoing the refund brings the line back to "to pack"', () => {
    const row = renderLine([])
    expect(row).toHaveTextContent('0/2')
    expect(screen.queryByTestId('pack-line-changes')).toBeNull()
  })
})
