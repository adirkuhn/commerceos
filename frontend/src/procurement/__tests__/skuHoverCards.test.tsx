// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { BookingDiscrepanciesPage } from '../BookingDiscrepanciesPage'
import { LineItemsSection } from '../LineItemsSection'
import type { PurchaseOrderLineItem } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../settings/hooks/useTenantSettings', () => ({ useTenantSettings: () => ({ settings: null }) }))
vi.mock('../hooks/useBookingDiscrepancies', () => ({
  useBookingDiscrepancies: () => ({ loading: false, error: null, report: {
    missing_items: [
      { booking_id: 'b-1', purchase_order_id: 'po-1', line_item_id: 'l-1', sku_id: 'sku-1', sku_code: 'FAR-500', product_name: 'Farofa', raw_description: 'Farofa 500g', expected_qty: 5, scanned_qty: 3, missing_qty: 2 },
      { booking_id: 'b-1', purchase_order_id: 'po-1', line_item_id: 'l-2', sku_id: null, sku_code: null, product_name: null, raw_description: 'Unknown box', expected_qty: 1, scanned_qty: 0, missing_qty: 1 },
    ],
    damaged_lost: [
      { booking_id: 'b-1', purchase_order_id: 'po-1', scan_id: 's-1', sku_id: 'sku-2', sku_code: 'CAL-1', product_name: 'Caldo', action_type: 'damaged', quantity: 1, reason: '', scanned_at: '2026-12-01T10:00:00Z', scanned_by: 'u' },
    ],
  } }),
}))

const line = {
  id: 'l-1', purchase_order_id: 'po-1', sku_id: 'sku-1', raw_sku: 'X', raw_description: 'Farofa 500g', position: 0, product_name: 'Farofa', sku_code: 'FAR-500',
  quantity: 5, units_per_purchased_item: 1, unit_cost_minor_units: 200, line_type: 'product', line_type_confirmed: true,
} as PurchaseOrderLineItem

describe('purchasing screens show SKU cards', () => {
  it('booking shortfalls and write-offs link the product to its SKU; an unlinked line is plain text', async () => {
    renderAt(<BookingDiscrepanciesPage token="tok" onClose={vi.fn()} />, '/procurement')
    expect(screen.getByRole('link', { name: 'Farofa' })).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(screen.getByText('Farofa'), '/skus/sku-1')
    expect(screen.queryByRole('link', { name: 'Unknown box' })).toBeNull()
  })

  it('write-offs link the product to its SKU', async () => {
    renderAt(<BookingDiscrepanciesPage token="tok" onClose={vi.fn()} />, '/procurement', '/procurement?tab=damaged-lost')
    await expectHoverCard(screen.getByText('Caldo'), '/skus/sku-2')
  })

  it('a purchase order’s linked line names its SKU with the SKU’s card', async () => {
    renderAt(<LineItemsSection purchaseOrderId="po-1" lineItems={[line]} currencyCode="EUR" onAdd={vi.fn()} onUpdate={vi.fn()} onRemove={vi.fn()} onRefresh={vi.fn()} />, '/procurement')
    expect(screen.getByRole('link', { name: 'Farofa' })).toHaveAttribute('href', '/skus/sku-1')
    await expectHoverCard(screen.getByText('Farofa'), '/skus/sku-1')
  })
})
