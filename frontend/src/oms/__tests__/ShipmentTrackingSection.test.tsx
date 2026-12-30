// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ShipmentTrackingSection } from '../ShipmentTrackingSection'
import type { Shipment } from '../../shipping/types'

vi.mock('../../shipping/api', () => ({
  listShipmentTrackingEvents: vi.fn(),
  refreshShipmentTracking: vi.fn(),
  cancelShipment: vi.fn(),
}))
import * as shippingApi from '../../shipping/api'

function shipment(overrides: Partial<Shipment> = {}): Shipment {
  return {
    id: 'ship-1', sales_order_id: 'so-1', connection_id: 'pn', carrier: 1, barcode: '3SABC',
    status: 1, status_main: 'registered', label_format: 'pdf',
    recipient: { person: 'Jane Doe', street: 'Damrak', city: 'Amsterdam', cc: 'NL' },
    created_at: '2026-10-01T00:00:00Z',
    ...overrides,
  }
}

const KEPT = /don’t hand over the old label/i

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(shippingApi.listShipmentTrackingEvents).mockResolvedValue([])
})

describe('ShipmentTrackingSection cancel outcome', () => {
  it('shows a stored "label kept" outcome on a cancelled shipment', async () => {
    render(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment({
      cancelled_at: '2026-10-02T00:00:00Z', cancel_note: 'English note', cancel_deleted_on_carrier: false, cancel_label_kept: true,
    })} />)
    expect(await screen.findByText(KEPT)).toBeInTheDocument()
    expect(screen.queryByText('English note')).not.toBeInTheDocument()
  })

  it('still shows the stored deleted outcome and the English note fallback', async () => {
    const { rerender } = render(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment({
      cancelled_at: '2026-10-02T00:00:00Z', cancel_note: 'English note', cancel_deleted_on_carrier: true,
    })} />)
    expect(await screen.findByText('Shipment deleted on MyParcel.')).toBeInTheDocument()
    rerender(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment({
      cancelled_at: '2026-10-02T00:00:00Z', cancel_note: 'English note',
    })} />)
    expect(await screen.findByText('English note')).toBeInTheDocument()
  })

  it('explains a kept label right after cancelling', async () => {
    vi.mocked(shippingApi.cancelShipment).mockResolvedValue({ deleted_on_myparcel: false, label_kept: true, message: 'English' })
    const onCancelled = vi.fn()
    const user = userEvent.setup()
    render(<ShipmentTrackingSection token="t" onCancelled={onCancelled} shipment={shipment()} />)

    await user.click(screen.getByRole('button', { name: 'Delete' }))
    await user.click(await screen.findByRole('button', { name: 'Cancel shipment' }))

    expect(await screen.findByText(KEPT)).toBeInTheDocument()
    expect(shippingApi.cancelShipment).toHaveBeenCalledWith('t', 'ship-1')
    expect(onCancelled).toHaveBeenCalled()
  })
})

describe('ShipmentTrackingSection for an own delivery label', () => {
  it('has no tracking: no refresh from a provider and no tracking line', async () => {
    render(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment({ carrier: 9001, barcode: 'OWN29443' })} />)
    expect(await screen.findByText(/OWN29443/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Refresh from provider' })).not.toBeInTheDocument()
    expect(screen.queryByText('No tracking updates yet.')).not.toBeInTheDocument()
    expect(shippingApi.listShipmentTrackingEvents).not.toHaveBeenCalled()
  })

  it('a cancelled own label says the label was cancelled, not MyParcel', async () => {
    render(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment({
      carrier: 9001, barcode: 'OWN29443', cancelled_at: '2026-12-12T00:00:00Z', cancel_note: 'Shipment deleted on MyParcel.', cancel_deleted_on_carrier: true,
    })} />)
    expect(await screen.findByText('Label cancelled.')).toBeInTheDocument()
    expect(screen.queryByText(/MyParcel/)).not.toBeInTheDocument()
  })

  it('cancelling an own label asks to cancel the label', async () => {
    const user = userEvent.setup()
    render(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment({ carrier: 9001, barcode: 'OWN29443' })} />)
    await user.click(screen.getByRole('button', { name: 'Delete' }))
    expect(await screen.findByText('Cancel this label?')).toBeInTheDocument()
  })
})

// #387: the carrier's expected delivery time, in the address's own zone.
describe('ShipmentTrackingSection delivery window', () => {
  it('shows the expected delivery time when the carrier gave one', async () => {
    render(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment({
      delivery_window: { start: '2026-07-15T17:15:00+02:00', end: '2026-07-15T19:45:00+02:00', type: 'expected', time_zone: 'Europe/Amsterdam' },
    })} />)
    expect(await screen.findByText('Expected delivery: Wednesday 15 July, 17:15–19:45')).toBeInTheDocument()
  })

  it('calls an estimate an estimate, and shows nothing without a window', async () => {
    const { rerender } = render(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment({
      delivery_window: { start: '2026-07-15T17:15:00+02:00', end: '2026-07-15T19:45:00+02:00', type: 'estimated', time_zone: 'Europe/Amsterdam' },
    })} />)
    expect(await screen.findByText('Estimated delivery: Wednesday 15 July, 17:15–19:45')).toBeInTheDocument()
    rerender(<ShipmentTrackingSection token="t" onCancelled={vi.fn()} shipment={shipment()} />)
    expect(screen.queryByText(/delivery:/)).toBeNull()
  })
})
