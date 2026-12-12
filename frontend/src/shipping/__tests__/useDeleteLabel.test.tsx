// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { useActiveLabel, useDeleteLabel, type ActiveLabel } from '../useDeleteLabel'
import { CodedApiError } from '../../api/codedApiError'

vi.mock('../api', () => ({ cancelShipment: vi.fn(), listShipmentsForOrder: vi.fn() }))
import * as api from '../api'

function Harness({ label, onDeleted }: { label: ActiveLabel; onDeleted: () => void }) {
  const d = useDeleteLabel({ token: 'tok', onDeleted })
  return (
    <>
      <button type="button" onClick={() => void d.deleteLabel(label)}>go</button>
      <p data-testid="outcome">{d.outcome}</p>
      <p data-testid="error">{d.error}</p>
      {d.confirmDialog}
    </>
  )
}

function Active({ orderId, version }: { orderId: string | null; version: number }) {
  const a = useActiveLabel('tok', orderId, version)
  return <p data-testid="active">{a ? `${a.id}/${a.carrier}` : 'none'}</p>
}

beforeEach(() => vi.resetAllMocks())

describe('useDeleteLabel', () => {
  it('asks, cancels an outside label and shows the carrier outcome', async () => {
    vi.mocked(api.cancelShipment).mockResolvedValue({ deleted_on_myparcel: false, label_kept: true, message: 'kept' })
    const onDeleted = vi.fn()
    render(<Harness label={{ id: 'sh-1', carrier: 1 }} onDeleted={onDeleted} />)

    await userEvent.click(screen.getByRole('button', { name: 'go' }))
    const ask = screen.getByRole('alertdialog')
    expect(within(ask).getByText(/deleted at the carrier/)).toBeInTheDocument()
    await userEvent.click(within(ask).getByRole('button', { name: 'Delete label' }))

    await waitFor(() => expect(screen.getByTestId('outcome').textContent).toMatch(/can’t delete a label once it’s announced/))
    expect(onDeleted).toHaveBeenCalledTimes(1)
  })

  it('shows the error and keeps the label when cancelling fails', async () => {
    vi.mocked(api.cancelShipment).mockRejectedValue(new CodedApiError('SHIPMENT_NOT_FOUND', 'x'))
    const onDeleted = vi.fn()
    render(<Harness label={{ id: 'sh-1', carrier: 9001 }} onDeleted={onDeleted} />)
    await userEvent.click(screen.getByRole('button', { name: 'go' }))
    await userEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Delete label' }))
    await waitFor(() => expect(screen.getByTestId('error').textContent).toBe('Shipment not found.'))
    expect(onDeleted).not.toHaveBeenCalled()
  })
})

describe('useActiveLabel', () => {
  it('finds the active label and reads again on a new version', async () => {
    vi.mocked(api.listShipmentsForOrder).mockResolvedValueOnce([
      { id: 'old', carrier: 1, cancelled_at: '2026-12-01T00:00:00Z' } as never, { id: 'new', carrier: 9001, cancelled_at: null } as never,
    ]).mockResolvedValueOnce([{ id: 'new', carrier: 9001, cancelled_at: '2026-12-12T00:00:00Z' } as never])
    const { rerender } = render(<Active orderId="so-1" version={0} />)
    await waitFor(() => expect(screen.getByTestId('active').textContent).toBe('new/9001'))
    rerender(<Active orderId="so-1" version={1} />)
    await waitFor(() => expect(screen.getByTestId('active').textContent).toBe('none'))
    expect(api.listShipmentsForOrder).toHaveBeenCalledTimes(2)
  })

  it('has none without an order', () => {
    render(<Active orderId={null} version={0} />)
    expect(screen.getByTestId('active').textContent).toBe('none')
    expect(api.listShipmentsForOrder).not.toHaveBeenCalled()
  })
})
