// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ExistingShipmentConfirmModal } from '../ExistingShipmentConfirmModal'
import type { Shipment } from '../types'

vi.mock('../api', () => ({
  cancelShipment: vi.fn(),
}))

import * as shippingApi from '../api'

function shipment(overrides: Partial<Shipment> = {}): Shipment {
  return {
    id: 'ship-1', sales_order_id: 'so-1', connection_id: 'conn-1', carrier: 1, barcode: '3SMYPA1',
    status: 1, status_main: 'registered', label_format: 'pdf',
    recipient: { person: 'Jane Doe', street: 'Damrak', city: 'Amsterdam', cc: 'NL' },
    created_at: '2026-08-23T00:00:00Z',
    ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('ExistingShipmentConfirmModal', () => {
  it('shows the existing shipment barcode and calls onReprint when confirmed', async () => {
    const onReprint = vi.fn()
    const onCancel = vi.fn()
    const onCreateNew = vi.fn()
    const user = userEvent.setup()
    render(<ExistingShipmentConfirmModal token="tok" shipment={shipment({ barcode: '3SMYPA9' })} onReprint={onReprint} onCancel={onCancel} onCreateNew={onCreateNew} />)

    expect(screen.getByText(/3SMYPA9/)).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: /Download & print again/ }))
    expect(onReprint).toHaveBeenCalled()
    expect(onCancel).not.toHaveBeenCalled()
  })

  it('calls onCancel without calling onReprint', async () => {
    const onReprint = vi.fn()
    const onCancel = vi.fn()
    const onCreateNew = vi.fn()
    const user = userEvent.setup()
    render(<ExistingShipmentConfirmModal token="tok" shipment={shipment()} onReprint={onReprint} onCancel={onCancel} onCreateNew={onCreateNew} />)

    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onCancel).toHaveBeenCalled()
    expect(onReprint).not.toHaveBeenCalled()
  })

  it('shows MyParcel\'s outcome and lets staff create a new shipment even when the delete was rejected', async () => {
    vi.mocked(shippingApi.cancelShipment).mockResolvedValue({
      deleted_on_myparcel: false,
      carrier_error: '422 label already printed',
      message: "MyParcel could not delete this shipment (422); marked as cancelled locally.",
    })
    const onCreateNew = vi.fn()
    const user = userEvent.setup()
    render(<ExistingShipmentConfirmModal token="tok" shipment={shipment()} onReprint={vi.fn()} onCancel={vi.fn()} onCreateNew={onCreateNew} />)

    await user.click(screen.getByRole('button', { name: /Wrong carrier\? Delete & create new/ }))

    await waitFor(() => expect(shippingApi.cancelShipment).toHaveBeenCalledWith('tok', 'ship-1'))
    expect(await screen.findByText(/could not delete this shipment \(422 label already printed\)/)).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Create new shipment' }))
    expect(onCreateNew).toHaveBeenCalled()
  })

  it('explains a label the carrier keeps (PostNL) instead of reporting a refusal', async () => {
    vi.mocked(shippingApi.cancelShipment).mockResolvedValue({
      deleted_on_myparcel: false, label_kept: true, message: 'PostNL keeps pre-announced labels.',
    })
    const onCreateNew = vi.fn()
    const user = userEvent.setup()
    render(<ExistingShipmentConfirmModal token="tok" shipment={shipment()} onReprint={vi.fn()} onCancel={vi.fn()} onCreateNew={onCreateNew} />)

    await user.click(screen.getByRole('button', { name: /Wrong carrier\? Delete & create new/ }))

    expect(await screen.findByText(/don’t hand over the old label/i)).toBeInTheDocument()
    expect(screen.queryByText(/could not delete/)).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Create new shipment' }))
    expect(onCreateNew).toHaveBeenCalled()
  })

  it('shows an error and stays on the original view when the cancel call itself fails', async () => {
    vi.mocked(shippingApi.cancelShipment).mockRejectedValue(new Error('network error'))
    const user = userEvent.setup()
    render(<ExistingShipmentConfirmModal token="tok" shipment={shipment()} onReprint={vi.fn()} onCancel={vi.fn()} onCreateNew={vi.fn()} />)

    await user.click(screen.getByRole('button', { name: /Wrong carrier\? Delete & create new/ }))

    expect(await screen.findByText('network error')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Download & print again/ })).toBeInTheDocument()
  })
})

describe('ExistingShipmentConfirmModal for an own delivery label', () => {
  it('offers to print it again or cancel it and make a new one, never naming MyParcel', async () => {
    vi.mocked(shippingApi.cancelShipment).mockResolvedValue({ deleted_on_myparcel: true, message: 'Shipment deleted on MyParcel.' })
    const onCreateNew = vi.fn()
    const user = userEvent.setup()
    render(<ExistingShipmentConfirmModal token="tok" shipment={shipment({ carrier: 9001, barcode: 'OWN29443' })} onReprint={vi.fn()} onCancel={vi.fn()} onCreateNew={onCreateNew} />)

    expect(screen.getByText(/own delivery label was already made for this order \(barcode OWN29443\)/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Print again' })).toBeInTheDocument()
    expect(screen.queryByText(/carrier/i)).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Cancel this label and make a new one' }))

    expect(await screen.findByText('Label cancelled.')).toBeInTheDocument()
    expect(screen.queryByText(/MyParcel/)).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Make a new label' }))
    expect(onCreateNew).toHaveBeenCalled()
  })
})
