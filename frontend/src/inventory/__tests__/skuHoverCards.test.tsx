// @vitest-environment jsdom
import { screen, within } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { ExpiryDiscardPage } from '../ExpiryDiscardPage'
import { BatchMovementHistoryPage, ProductMovementHistoryPage, SKUMovementHistoryPage } from '../MovementHistoryPages'
import { SKUStockPanel } from '../SKUStockPanel'
import type { SKU } from '../../pms/types'
import type { Batch, StockMovement } from '../types'

vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../api', () => ({
  listStockMovements: vi.fn(), listBatches: vi.fn().mockResolvedValue([]), listBatchMovements: vi.fn().mockResolvedValue([]),
  getSKUStockLevel: vi.fn(), listCloseToExpiryBatches: vi.fn().mockResolvedValue([]),
}))
vi.mock('../closeToExpiry/api', () => ({ listCloseToExpiry: vi.fn(), acknowledgeBatchExpiry: vi.fn(), unacknowledgeBatchExpiry: vi.fn() }))
vi.mock('../hooks/useSKUStock', () => ({ useSKUStock: () => ({ level: null, batches: [], loading: false, error: null }) }))

import * as inventoryApi from '../api'
import * as closeToExpiryApi from '../closeToExpiry/api'

const sku = { id: 'sku-1', variant_id: 'v-1', sku_code: 'FAR-500', price_minor_units: 450, currency_code: 'EUR', is_virtual: false } as SKU
const movement: StockMovement = { id: 'm-1', tenant_id: 't-1', created_at: '2026-12-01T10:00:00Z', sku_id: 'sku-1', warehouse_id: 'w-1', type: 'receipt', quantity_delta: 3, occurred_at: '2026-12-01T10:00:00Z', reason: '' }
const warehouses = [{ id: 'w-1', name: 'Main' }]

describe('inventory screens show SKU cards', () => {
  it('expired and discarded rows link the product to its SKU', async () => {
    const expiredReview = { batches: [{ batch_id: 'b-1', sku_id: 'sku-1', sku_code: 'FAR-500', product_name: 'Farofa', warehouse_id: 'w-1', warehouse_name: 'Main', lot_number: 'L1', expiry_date: '2026-12-01', quantity: 2 }],
      loading: false, error: null, extend: vi.fn(), dismiss: vi.fn(), refresh: vi.fn() }
    const discardsReport = { discards: [{ id: 'd-1', sku_id: 'sku-2', sku_code: 'CAL-1', product_name: 'Caldo', warehouse_name: 'Main', type: 'lost', quantity: 1, reason: '', discarded_at: '2026-12-01T10:00:00Z' }],
      total: 1, loading: false, error: null, refresh: vi.fn() }
    const props = { token: 't', onClose: vi.fn(), expiredReview, discardsReport, discardHook: { discarding: false, error: null, discard: vi.fn() } } as unknown as Parameters<typeof ExpiryDiscardPage>[0]

    renderAt(<ExpiryDiscardPage {...props} />, '/inventory', '/inventory/expiry')
    expect(screen.getByRole('link', { name: 'Farofa' })).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(screen.getByText('Farofa'), '/skus/sku-1')

    renderAt(<ExpiryDiscardPage {...props} />, '/inventory', '/inventory/expiry?tab=discarded')
    await expectHoverCard(screen.getByText('Caldo'), '/skus/sku-2')
  })

  it('expiring rows link the product to its SKU too', async () => {
    const window = { window_days: 30, min_days_left: 16, from: '2026-12-01', to: '2026-12-31', open_count: 1, acknowledged_count: 0 }
    vi.mocked(closeToExpiryApi.listCloseToExpiry).mockResolvedValue({ today: '2026-12-15', window, windows: [window], page: 1, per_page: 50, total: 1,
      items: [{ batch_id: 'b-3', lot_number: 'L3', expiry_date: '2026-12-30', days_left: 15, quantity: 4, warehouse_id: 'w-1', warehouse_name: 'Main',
        sku_id: 'sku-3', sku_code: 'PQ-1', product_id: 'p-3', product_name: 'Pão de queijo', image_url: '', price_minor_units: 650, currency_code: 'EUR' }] })
    const props = { token: 't', onClose: vi.fn(), expiredReview: { batches: [], loading: false, error: null, extend: vi.fn(), dismiss: vi.fn(), refresh: vi.fn() },
      discardsReport: { discards: [], total: 0, loading: false, error: null, refresh: vi.fn() },
      discardHook: { discarding: false, error: null, discard: vi.fn() } } as unknown as Parameters<typeof ExpiryDiscardPage>[0]

    renderAt(<ExpiryDiscardPage {...props} />, '/inventory', '/inventory/expiry?tab=expiring')
    expect(await screen.findByRole('link', { name: 'Pão de queijo' })).toHaveAttribute('href', '/skus/sku-3')
    await expectHoverCard(screen.getByText('Pão de queijo'), '/skus/sku-3')
  })

  it('movement history links each SKU code', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([movement])
    renderAt(<ProductMovementHistoryPage token="t" productName="Farofa" skus={[sku]} warehouses={warehouses} onClose={vi.fn()} />, '/inventory')
    await expectHoverCard(within(await screen.findByRole('table')).getByText('FAR-500'), '/skus/sku-1')
  })

  it('a SKU’s and a batch’s history name the SKU with its card', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([])
    const { unmount } = renderAt(<SKUMovementHistoryPage token="t" sku={sku} warehouses={warehouses} onClose={vi.fn()} />, '/inventory')
    await expectHoverCard(screen.getByText('FAR-500'), '/skus/sku-1')
    unmount()

    const batch = { id: 'b-1', sku_id: 'sku-1', warehouse_id: 'w-1', lot_number: 'L7' } as Batch
    renderAt(<BatchMovementHistoryPage token="t" sku={sku} batch={batch} warehouses={warehouses} onClose={vi.fn()} />, '/inventory')
    expect(screen.getByText(/Lot L7/)).toHaveTextContent('FAR-500 · Lot L7')
    await expectHoverCard(screen.getByText('FAR-500'), '/skus/sku-1')
  })

  it('a SKU’s stock panel names the SKU with its card', async () => {
    renderAt(<SKUStockPanel token="t" productId="p-1" sku={sku} warehouses={warehouses} onSKUUpdated={vi.fn()} onStockChanged={vi.fn()}
      onViewHistory={vi.fn()} onViewBatchHistory={vi.fn()} />, '/inventory')
    await expectHoverCard(screen.getByText('FAR-500'), '/skus/sku-1')
  })
})
