// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { PackAddedItemsList } from '../PackAddedItemsList'
import type { PackScan, PackScanSKU } from '../../scanner/types'

vi.mock('../../pms/api', () => ({ listProductMedia: vi.fn().mockResolvedValue([]) }))

const scan = (o: Partial<PackScan>): PackScan => ({
  id: 's1', session_id: 'pack-1', line_item_id: null, sku_id: 'sku-jam', action_type: 'new_item', quantity: 1,
  scanned_at: '', scanned_by: '', ...o,
})
const skus: PackScanSKU[] = [
  { sku_id: 'sku-jam', sku_code: 'JAM-1', product_id: 'p-jam', product_name: 'Guava jam', featured_media_id: null },
  { sku_id: 'sku-gift', sku_code: 'GIFT-1', product_id: 'p-gift', product_name: 'Sample sachet', featured_media_id: null },
]

function renderList(scans: PackScan[], readOnly = false, onRemove = vi.fn()) {
  render(<MemoryRouter><PackAddedItemsList token="tok" scans={scans} skus={skus} currency="EUR" readOnly={readOnly} onRemove={onRemove} /></MemoryRouter>)
  return onRemove
}

describe('PackAddedItemsList', () => {
  it('lists each added item with its SKU, quantity and Free or its price', () => {
    renderList([
      scan({ id: 's1', price_minor_units: 799, quantity: 2 }),
      scan({ id: 's2', sku_id: 'sku-gift', action_type: 'freebie' }),
      scan({ id: 's3', action_type: 'refund', line_item_id: 'li-1' }),
      scan({ id: 's4', shipped_without: true }),
    ])
    const items = screen.getAllByTestId('added-item')
    expect(items).toHaveLength(2)
    expect(items[0]).toHaveTextContent('Guava jam')
    expect(items[0]).toHaveTextContent('JAM-1')
    expect(items[0]).toHaveTextContent('2 ×')
    expect(items[0]).toHaveTextContent('7.99')
    expect(items[1]).toHaveTextContent('Sample sachet')
    expect(items[1]).toHaveTextContent('Free')
  })

  it('removes an item until packing is finished', async () => {
    const onRemove = renderList([scan({ id: 's1', price_minor_units: 799 })])
    await userEvent.click(within(screen.getByTestId('added-item')).getByRole('button', { name: 'Remove Guava jam' }))
    expect(onRemove).toHaveBeenCalledWith('s1')
  })

  it('cannot remove when read only, and shows nothing without added items', () => {
    renderList([scan({ id: 's1', price_minor_units: 799 })], true)
    expect(screen.queryByRole('button', { name: /Remove/ })).not.toBeInTheDocument()
  })

  it('renders nothing without added items', () => {
    renderList([scan({ id: 's1', action_type: 'pack', line_item_id: 'li-1' })])
    expect(screen.queryByRole('region', { name: 'Added to the box' })).not.toBeInTheDocument()
  })
})
