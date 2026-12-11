// @vitest-environment jsdom
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { PackedOrderPanel } from '../PackedOrderPanel'
import type { PackedOrder, SalesOrder } from '../../../oms/types'

const label = { openLabel: vi.fn(), createLabel: vi.fn(), ownDelivery: false, canCreateLabel: false, shippingConnection: null as object | null, createdShipmentId: null as string | null }
vi.mock('../../useShippingLabel', () => ({ useShippingLabel: () => label }))
vi.mock('../../ShippingLabelFlow', () => ({ ShippingLabelFlow: () => null }))
const session = { scans: { lines: [{ id: 'li-1', name: 'Gouda', ordered: 2, scanned: 2 }, { id: 'li-2', name: 'Brie', ordered: 3, scanned: 1 }],
  changes: [{ id: 'sc-1', action: 'refund', lineName: 'Brie', quantity: 2, reason: 'broken' }] } as object | null, error: '' }
const gotSession: string[] = []
vi.mock('../usePackedSession', () => ({ usePackedSession: (_t: string, id: string) => { gotSession.push(id); return session } }))
vi.mock('../../../format/DateFormatProvider', () => ({ useDateFormat: () => ({ formatDateTime: () => '10 Dec 14:05' }) }))

const order = {
  id: 'so-1', tenant_id: 't-1', source: 'woocommerce', external_order_id: 'e', payment_status: 'paid',
  number: '1001', order_key: '', status: 'processing', currency_code: 'EUR',
  discount_total_minor_units: 0, shipping_total_minor_units: 0, tax_total_minor_units: 0,
  total_minor_units: 5000, occurred_at: '2026-12-10T09:00:00Z', created_at: '2026-12-10T09:00:00Z', fulfilled: false,
} satisfies SalesOrder

function show(entry: Partial<PackedOrder> = {}, onLabelMade = vi.fn()) {
  render(
    <MemoryRouter>
      <PackedOrderPanel token="tok" entry={{ sales_order: order, packed_at: '2026-12-10T13:05:00Z', packed_by: 'u-1', label: null, packing_session_id: 'ps-1', ...entry }}
        nameFor={() => 'Bo'} onError={vi.fn()} onLabelMade={onLabelMade} />
    </MemoryRouter>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  gotSession.length = 0
  Object.assign(label, { ownDelivery: false, canCreateLabel: false, shippingConnection: null, createdShipmentId: null })
})

describe('PackedOrderPanel', () => {
  it('reprints the label and lists the items packed', () => {
    show({ label: { shipment_id: 'sh-1', carrier: 1, barcode: '3SABC', tracking_url: 'https://track/3SABC' } })

    expect(screen.getByText('Packed 10 Dec 14:05 by Bo')).toBeTruthy()
    expect(screen.getByText('PostNL · 3SABC')).toBeTruthy()
    expect(screen.getByRole('link', { name: 'Track' }).getAttribute('href')).toBe('https://track/3SABC')
    fireEvent.click(screen.getByRole('button', { name: 'Print label' }))
    expect(label.openLabel).toHaveBeenCalledWith('sh-1')
  })

  it('shows what packing scanned per line and what it changed', () => {
    show()

    expect(gotSession).toContain('ps-1')
    const lines = screen.getAllByTestId('packed-line').map(li => li.textContent)
    expect(lines).toEqual(['Gouda2 of 2 scanned', 'Brie1 of 3 scanned'])
    const changes = screen.getByRole('region', { name: 'Changes' })
    expect(changes.textContent).toContain('Refunded · Brie · broken')
    expect(changes.textContent).toContain('× 2')
  })

  it('makes a missing label through the usual flow and re-reads the list after', () => {
    label.shippingConnection = { id: 'c-1' }
    label.canCreateLabel = true
    const onLabelMade = vi.fn()
    show({}, onLabelMade)

    expect(screen.getByText('No label yet')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Create label' }))
    expect(label.createLabel).toHaveBeenCalled()
    expect(onLabelMade).not.toHaveBeenCalled()
  })

  it('makes the own delivery label for an own delivery order', () => {
    Object.assign(label, { ownDelivery: true, canCreateLabel: true })
    show()
    expect(screen.getByText('Own delivery')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Create label' }))
    expect(label.createLabel).toHaveBeenCalled()
  })
})
