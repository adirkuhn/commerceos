// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { PackingLineList } from '../PackingLineList'
import type { PackScan, PackScanSKU, PickingSessionLineItem } from '../types'

vi.mock('../../pms/api', () => ({ listProductMedia: vi.fn().mockResolvedValue([]) }))

const lineA: PickingSessionLineItem = { id: 'li-1', sku_id: 'sku-a', name: 'Product A', sku_code: 'A-1', barcode: '', quantity: 2, price_minor_units: 100, total_minor_units: 200 }
const productC: PackScanSKU = { sku_id: 'sku-c', sku_code: 'C-1', product_id: 'prod-c', product_name: 'Product C', featured_media_id: null }

function scan(overrides: Partial<PackScan>): PackScan {
  return { id: 's1', session_id: 'p1', line_item_id: 'li-1', sku_id: 'sku-a', action_type: 'pack', quantity: 1, scanned_at: '2026-08-22T10:00:00Z', scanned_by: 'u1', ...overrides }
}

function covered(scans: PackScan[]): Map<string, number> {
  let n = 0
  for (const s of scans) n += s.action_type === 'substitute' ? (s.shipped_without ? 0 : s.original_quantity_covered ?? 0) : s.quantity
  return new Map([['li-1', n]])
}

function renderLine(scans: PackScan[], skus: PackScanSKU[] = []) {
  render(
    <PackingLineList token="tok" sessionId="p1" lineItems={[lineA]} packedByLineItem={covered(scans)}
      scans={scans} skus={skus} readOnly={false} onOpenLine={vi.fn()} />,
  )
  return screen.getByRole('button')
}

describe('PackingLineList changes (scanner)', () => {
  it('2 scanned: green check and 2 / 2, as before', () => {
    const row = renderLine([scan({ id: 's1' }), scan({ id: 's2' })])
    expect(row).toHaveTextContent('2 / 2')
    expect(row.querySelector('.text-green-400')).not.toBeNull()
    expect(screen.queryByTestId('pack-line-changes')).toBeNull()
  })

  it('2 refunded: struck through, "do not pack", the reason, no green check', () => {
    const row = renderLine([scan({ action_type: 'refund', quantity: 2, reason: 'Damaged jar' })])
    expect(within(row).getByText('Product A')).toHaveClass('line-through')
    expect(row).toHaveTextContent('Refunded × 2 – do not pack')
    expect(row).toHaveTextContent('Reason: Damaged jar')
    expect(row.querySelector('.text-green-400')).toBeNull()
    expect(row).not.toHaveTextContent('2 / 2')
  })

  it('2 replaced by 3 of Product C: struck through, with the product and its SKU', () => {
    const row = renderLine([scan({ sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 2 })], [productC])
    expect(within(row).getByText('Product A')).toHaveClass('line-through')
    expect(row).toHaveTextContent('Replaced by')
    const replacement = within(row).getByTestId('pack-replacement')
    expect(replacement).toHaveTextContent('3 × Product C')
    expect(replacement).toHaveTextContent('C-1')
  })

  it('1 scanned, 1 refunded', () => {
    const row = renderLine([scan({ id: 's1' }), scan({ id: 's2', action_type: 'refund', quantity: 1 })])
    expect(row).toHaveTextContent('1 packed·1 refunded')
    expect(within(row).getByText('Product A')).not.toHaveClass('line-through')
  })

  it('1 scanned, 1 replaced', () => {
    const row = renderLine([scan({ id: 's1' }), scan({ id: 's2', sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 1 })], [productC])
    expect(row).toHaveTextContent('1 packed·1 replaced by')
    expect(within(row).getByTestId('pack-replacement')).toHaveTextContent('3 × Product C')
  })

  it('1 refunded, 1 still open: to pack, not finished', () => {
    const row = renderLine([scan({ action_type: 'refund', quantity: 1 })])
    expect(row).toHaveTextContent('1 refunded·1 to pack')
    expect(row).toHaveTextContent('0 / 1')
  })

  it('a replacement shipped without shows as missing, not replaced', () => {
    const row = renderLine([scan({ sku_id: 'sku-c', action_type: 'substitute', quantity: 3, original_quantity_covered: 2, shipped_without: true })], [productC])
    expect(row).toHaveTextContent('2 missing – shipped without the replacement')
    expect(row).not.toHaveTextContent('Replaced by')
    expect(screen.queryByTestId('pack-replacement')).toBeNull()
  })
})
