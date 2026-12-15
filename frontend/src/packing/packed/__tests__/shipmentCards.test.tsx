// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../../test/renderAt'
import { expectHoverCard } from '../../../test/hoverCard'
import { PackedOrdersList } from '../PackedOrdersList'
import { PackageRow } from '../../../handover/PackageRow'
import { PackedOrderPanel } from '../PackedOrderPanel'
import type { SalesOrder } from '../../../oms/types'

vi.mock('../../../shipping/api', () => ({ getShipment: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../../oms/api', () => ({ getSalesOrder: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../useShippingLabel', () => ({ useShippingLabel: () => ({ openLabel: vi.fn(), createLabel: vi.fn(), clear: vi.fn(), ownDelivery: false,
  canCreateLabel: false, shippingConnection: null, createdShipmentId: null }) }))
vi.mock('../../ShippingLabelFlow', () => ({ ShippingLabelFlow: () => null }))
vi.mock('../usePackedSession', () => ({ usePackedSession: () => ({ scans: null, error: '' }) }))
vi.mock('../../../format/DateFormatProvider', () => ({ useDateFormat: () => ({ formatDateTime: () => '10 Dec 14:05', formatTime: () => '14:05' }) }))

const order = { id: 'so-1', number: '1001', currency_code: 'EUR' } as SalesOrder

describe('shipment cards', () => {
  it('a packed order’s label shows its shipment’s card (the row selects the order, so no link)', async () => {
    renderAt(<PackedOrdersList packed={{ from: '2026-12-10', to: '2026-12-10', entries: [{ sales_order: order, packed_at: '2026-12-10T13:05:00Z', packed_by: 'u-1',
      packing_session_id: 'ps-1', label: { shipment_id: 'sh-1', carrier: 1, barcode: '3SEXAMPLE1', tracking_url: '' } }], total: 1 }}
      loading={false} error="" isOwnDelivery={() => false} selectedId={null} nameFor={() => 'Example'} onSelect={vi.fn()} />, '/packing')

    await expectHoverCard(screen.getByText('PostNL · 3SEXAMPLE1'), '/shipments/sh-1')
  })

  it('a handover package’s barcode shows its shipment’s card, without a link on the scanning desk', async () => {
    renderAt(<ul><PackageRow p={{ shipment_id: 'sh-2', sales_order_id: 'so-1', order_number: '1001', barcode: '3SEXAMPLE2', carrier: 1, recipient_name: 'Example Person',
      postal_code: '1234 AB', city: 'Utrecht', courier_id: null }} action={null} /></ul>, '/handover')

    expect(screen.queryByRole('link', { name: /3SEXAMPLE2/ })).toBeNull()
    await expectHoverCard(screen.getByText('PostNL · 3SEXAMPLE2'), '/shipments/sh-2')
  })

  it('a packed order’s panel links its label to the shipment', async () => {
    renderAt(<PackedOrderPanel token="tok" entry={{ sales_order: order, packed_at: '2026-12-10T13:05:00Z', packed_by: 'u-1', packing_session_id: 'ps-1',
      label: { shipment_id: 'sh-3', carrier: 1, barcode: '3SEXAMPLE3', tracking_url: '' } }} nameFor={() => 'Example'} onError={vi.fn()} onLabelMade={vi.fn()} />, '/packing')

    expect(screen.getByRole('link', { name: 'PostNL · 3SEXAMPLE3' })).toHaveAttribute('href', '/shipments/sh-3')
    await expectHoverCard(screen.getByText('PostNL · 3SEXAMPLE3'), '/shipments/sh-3')
  })
})
