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
  getSKUStockLevel: vi.fn(), getWarehouse: vi.fn().mockRejectedValue(new Error('offline')), getBatch: vi.fn().mockRejectedValue(new Error('offline')),
}))
vi.mock('../closeToExpiry/api', () => ({ listCloseToExpiry: vi.fn(), acknowledgeBatchExpiry: vi.fn(), unacknowledgeBatchExpiry: vi.fn() }))
const stock = vi.hoisted(() => ({ batches: [] as unknown[] }))
vi.mock('../hooks/useSKUStock', () => ({ useSKUStock: () => ({ level: null, batches: stock.batches, loading: false, error: null }) }))

import * as inventoryApi from '../api'
import * as closeToExpiryApi from '../closeToExpiry/api'

const sku = { id: 'sku-1', variant_id: 'v-1', sku_code: 'FAR-500', price_minor_units: 450, currency_code: 'EUR', is_virtual: false } as SKU
const warehouses = [{ id: 'w-1', name: 'Main' }]
const lotted: StockMovement = { id: 'm-1', tenant_id: 't-1', created_at: '2026-12-01T10:00:00Z', sku_id: 'sku-1', warehouse_id: 'w-1', batch_id: 'b-1', type: 'receipt', quantity_delta: 3, occurred_at: '2026-12-01T10:00:00Z', reason: '' }
const lot = { id: 'b-1', sku_id: 'sku-1', warehouse_id: 'w-1', lot_number: 'L7', quantity: 3, is_general_ledger: false } as Batch

function expiryProps() {
  return {
    token: 't', onClose: vi.fn(),
    expiredReview: { batches: [{ batch_id: 'b-1', sku_id: 'sku-1', sku_code: 'FAR-500', product_name: 'Farofa', warehouse_id: 'w-1', warehouse_name: 'Main', lot_number: 'L1', expiry_date: '2026-12-01', quantity: 2 }],
      loading: false, error: null, extend: vi.fn(), dismiss: vi.fn(), refresh: vi.fn() },
    discardsReport: { discards: [{ id: 'd-1', sku_id: 'sku-2', sku_code: 'CAL-1', product_name: 'Caldo', warehouse_id: 'w-2', warehouse_name: 'Back room', batch_id: 'b-2', lot_number: 'L2', type: 'lost', quantity: 1, reason: '', discarded_at: '2026-12-01T10:00:00Z' }],
      total: 1, loading: false, error: null, refresh: vi.fn() },
    discardHook: { discarding: false, error: null, discard: vi.fn() },
  } as unknown as Parameters<typeof ExpiryDiscardPage>[0]
}

describe('inventory screens show warehouse and lot cards', () => {
  it('expired rows link their warehouse and lot', async () => {
    renderAt(<ExpiryDiscardPage {...expiryProps()} />, '/inventory', '/inventory/expiry')
    const row = screen.getByText('Farofa').closest('tr')!
    expect(within(row).getByRole('link', { name: 'Main' })).toHaveAttribute('href', '/warehouses/w-1')
    await expectHoverCard(within(row).getByText('Main'), '/warehouses/w-1')
    expect(within(row).getByRole('link', { name: 'L1' })).toHaveAttribute('href', '/lots/b-1')
    await expectHoverCard(within(row).getByText('L1'), '/lots/b-1')
  })

  it('discarded rows link their warehouse and lot', async () => {
    renderAt(<ExpiryDiscardPage {...expiryProps()} />, '/inventory', '/inventory/expiry?tab=discarded')
    await expectHoverCard(screen.getByText('Back room'), '/warehouses/w-2')
    await expectHoverCard(screen.getByText('L2'), '/lots/b-2')
  })

  it('expiring rows link their warehouse and lot', async () => {
    const window = { window_days: 30, min_days_left: 16, from: '2026-12-01', to: '2026-12-31', open_count: 1, acknowledged_count: 0 }
    vi.mocked(closeToExpiryApi.listCloseToExpiry).mockResolvedValue({ today: '2026-12-15', window, windows: [window], page: 1, per_page: 50, total: 1,
      items: [{ batch_id: 'b-3', lot_number: 'L3', expiry_date: '2026-12-30', days_left: 15, quantity: 4, warehouse_id: 'w-1', warehouse_name: 'Main',
        sku_id: 'sku-3', sku_code: 'PQ-1', product_id: 'p-3', product_name: 'Pão de queijo', image_url: '', price_minor_units: 650, currency_code: 'EUR' }] })
    const props = { ...expiryProps(), expiredReview: { batches: [], loading: false, error: null, extend: vi.fn(), dismiss: vi.fn(), refresh: vi.fn() } } as unknown as Parameters<typeof ExpiryDiscardPage>[0]

    renderAt(<ExpiryDiscardPage {...props} />, '/inventory', '/inventory/expiry?tab=expiring')
    await expectHoverCard(await screen.findByText('Main'), '/warehouses/w-1')
    await expectHoverCard(screen.getByText(/L3/), '/lots/b-3')
  })

  it('product and SKU history link each movement’s warehouse and lot', async () => {
    vi.mocked(inventoryApi.listStockMovements).mockResolvedValue([lotted])
    vi.mocked(inventoryApi.listBatches).mockResolvedValue([lot])
    const { unmount } = renderAt(<ProductMovementHistoryPage token="t" productName="Farofa" skus={[sku]} warehouses={warehouses} onClose={vi.fn()} />, '/inventory')
    const table = await screen.findByRole('table')
    await expectHoverCard(await within(table).findByText('L7'), '/lots/b-1')
    await expectHoverCard(within(table).getByText('Main'), '/warehouses/w-1')
    unmount()

    renderAt(<SKUMovementHistoryPage token="t" sku={sku} warehouses={warehouses} onClose={vi.fn()} />, '/inventory')
    const skuTable = await screen.findByRole('table')
    await expectHoverCard(await within(skuTable).findByText('L7'), '/lots/b-1')
    await expectHoverCard(within(skuTable).getByText('Main'), '/warehouses/w-1')
  })

  it('a lot’s own history links the warehouse but never the lot itself', async () => {
    vi.mocked(inventoryApi.listBatchMovements).mockResolvedValue([lotted])
    renderAt(<BatchMovementHistoryPage token="t" sku={sku} batch={lot} warehouses={warehouses} onClose={vi.fn()} />, '/inventory')
    const table = await screen.findByRole('table')
    await expectHoverCard(await within(table).findByText('Main'), '/warehouses/w-1')
    expect(screen.queryByRole('link', { name: 'L7' })).toBeNull()
  })

  it('a SKU’s stock rows (which open an action) show the lot’s and warehouse’s cards without a link', async () => {
    stock.batches = [lot]
    renderAt(<SKUStockPanel token="t" productId="p-1" sku={sku} warehouses={warehouses} onSKUUpdated={vi.fn()} onStockChanged={vi.fn()}
      onViewHistory={vi.fn()} onViewBatchHistory={vi.fn()} />, '/inventory')
    expect(screen.queryByRole('link', { name: 'L7' })).toBeNull()
    await expectHoverCard(screen.getByText('L7'), '/lots/b-1')
    await expectHoverCard(screen.getByText('Main'), '/warehouses/w-1')
    stock.batches = []
  })
})
