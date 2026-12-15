// @vitest-environment jsdom
import { fireEvent, screen, within } from '@testing-library/react'
import { OPEN_DELAY } from '../../entities/EntityHoverCard'
import { describe, it, expect, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { PickingQueueSidebar } from '../../picking/PickingQueueSidebar'
import { PickingSessionHeader } from '../../picking/PickingSessionHeader'
import { PickLineList } from '../../picking/PickLineList'
import { PackageRow } from '../../handover/PackageRow'
import { TodayList } from '../../handover/TodayList'
import { DeliveryStopCard } from '../../deliveries/DeliveryStopCard'
import { OrderCustomerLink } from '../OrderCards'
import type { QueueEntry, SalesOrder } from '../types'
import type { PickingSessionLineItem } from '../../scanner/types'
import type { DeliveryStop } from '../../deliveries/types'

vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ ready: true, isOn: () => true }) }))
vi.mock('../../pms/api', () => ({ listProductMedia: vi.fn().mockResolvedValue([]), getProduct: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../api', () => ({ getSalesOrder: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../customers/api', () => ({ getCustomer: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../deliveries/courierApi', () => ({ getCourier: vi.fn().mockRejectedValue(new Error('offline')) }))

function order(overrides: Partial<SalesOrder> = {}): SalesOrder {
  return {
    id: 'so-1', tenant_id: 't1', source: 'woocommerce', external_order_id: '501', number: '501', order_key: 'k',
    status: 'processing', payment_status: 'paid', currency_code: 'EUR', discount_total_minor_units: 0,
    shipping_total_minor_units: 0, tax_total_minor_units: 0, total_minor_units: 1000, occurred_at: '', created_at: '',
    customer_id: 'c-1', billing: { first_name: 'Jane', last_name: 'Doe' } as SalesOrder['billing'],
    ...overrides,
  }
}

describe('fulfilment screens show order, customer, product and courier cards', () => {
  it('queue rows show the customer card -- not one for the order the row opens -- without nesting links in the row button', async () => {
    const entries: QueueEntry[] = [{ sales_order: order(), lock: null, in_packing: false }]
    renderAt(<PickingQueueSidebar entries={entries} loading={false} error="" activeOrderId={null} activeInProgress={false}
      viewId={null} nameFor={id => id} onSelect={vi.fn()} />, '/')

    const row = screen.getByRole('button', { pressed: false })
    expect(within(row).queryByRole('link')).toBeNull()
    await expectHoverCard(within(row).getByText('Jane Doe'), '/customers/c-1')
    fireEvent.pointerOver(within(row).getByText('#501'), { pointerType: 'mouse' })
    await new Promise(r => setTimeout(r, OPEN_DELAY + 50))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('the session header shows the customer card only, so a tap never leaves the session', async () => {
    renderAt(<PickingSessionHeader order={order()} pausing={false} readOnly={false} onPause={vi.fn()} onStartOver={vi.fn()} onComplete={vi.fn()} />, '/')

    expect(screen.queryByRole('link')).toBeNull()
    await expectHoverCard(screen.getByText('Jane Doe'), '/customers/c-1')
  })

  it('a pick line shows the product card', async () => {
    const line: PickingSessionLineItem = { id: 'li-1', sku_id: 'sku-1', product_id: 'p-1', name: 'Tapioca 500g', sku_code: 'TAP-1', barcode: '789', quantity: 6, price_minor_units: 458, total_minor_units: 2747 }
    renderAt(<PickLineList token="tok" sessionId="s1" lineItems={[line]} pickedByLineItem={new Map()} readOnly={false} onOpenLine={vi.fn()} />, '/')

    await expectHoverCard(screen.getByText('Tapioca 500g'), '/products/p-1')
  })

  it('a handover package shows the order card; today’s handovers link each order', async () => {
    renderAt(<>
      <ul><PackageRow p={{ shipment_id: 'sh-1', sales_order_id: 'so-1', order_number: '1001', barcode: '3S1', carrier: 1, recipient_name: 'Jane', postal_code: '', city: '', courier_id: null }} action={null} /></ul>
      <TodayList nameFor={id => id} onPrint={vi.fn()} handovers={[{ id: 'h-1', handler: 'courier:k1', created_by: 'u', created_at: '2026-12-12T09:00:00Z', items: [
        { shipment_id: 'sh-2', sales_order_id: 'so-2', order_number: '1002', barcode: '', recipient_name: '', postal_code: '', city: '' },
        { shipment_id: 'sh-3', sales_order_id: 'so-3', order_number: '1003', barcode: '', recipient_name: '', postal_code: '', city: '' },
      ] }]} />
    </>, '/')

    await expectHoverCard(screen.getByText('#1001'), '/sales-orders/so-1')
    expect(screen.getByRole('link', { name: '#1002' })).toHaveAttribute('href', '/sales-orders/so-2')
    expect(screen.getByRole('link', { name: '#1003' })).toHaveAttribute('href', '/sales-orders/so-3')
  })

  it('a delivery stop links its order and its courier', async () => {
    const stop: DeliveryStop = {
      sales_order_id: 'so-1', number: '501', status: 'processing', slot_start: '', slot_end: '', customer_note: '', has_cold_chain: false, lines: [],
      recipient: { name: 'Jane Doe', company: '', address_1: '', address_2: '', postcode: '', city: '', country: 'NL', phone: '', email: '' },
    }
    renderAt(<ol><DeliveryStopCard stop={stop} index={0} courier="Jan" courierId="k-1" /></ol>, '/')

    await expectHoverCard(screen.getByRole('link', { name: 'Open order 501' }), '/sales-orders/so-1')
    expect(screen.getByRole('link', { name: 'Jan' })).toHaveAttribute('href', '/couriers/k-1')
  })

  it('links an order’s customer only when the order has one', () => {
    renderAt(<><OrderCustomerLink order={order()} /><OrderCustomerLink order={order({ id: 'so-2', customer_id: null, billing: { first_name: 'Walk', last_name: 'In' } as SalesOrder['billing'] })} /></>, '/')

    expect(screen.getByRole('link', { name: 'Jane Doe' })).toHaveAttribute('href', '/customers/c-1')
    expect(screen.getByText('Walk In').closest('a')).toBeNull()
  })
})
