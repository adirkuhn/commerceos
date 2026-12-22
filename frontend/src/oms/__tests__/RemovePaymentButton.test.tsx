// @vitest-environment jsdom
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, fireEvent, waitFor, within } from '@testing-library/react'
import { RemovePaymentButton } from '../RemovePaymentButton'
import type { PaymentRemoval } from '../types'
import { getSalesOrderPaymentRemoval } from '../api'

vi.mock('../api', () => ({ getSalesOrderPaymentRemoval: vi.fn() }))

const paidOrder = { id: 'so-1', status: 'processing', date_paid: '2026-12-10T09:30:00Z', payment_status: 'paid' } as const
const allowed: PaymentRemoval = { allowed: true, code: '', message: '', invoice_id: 'inv-1', invoice_number: '2026-0007', invoice_payment_ids: ['pay-1'] }

describe('RemovePaymentButton', () => {
  beforeEach(() => vi.mocked(getSalesOrderPaymentRemoval).mockReset())

  it('removes the payment once confirmed, saying the invoice payment goes too', async () => {
    vi.mocked(getSalesOrderPaymentRemoval).mockResolvedValue(allowed)
    const onRemove = vi.fn().mockResolvedValue(undefined)
    render(<RemovePaymentButton token="tok" order={paidOrder} onRemove={onRemove} onError={vi.fn()} />)

    fireEvent.click(await screen.findByRole('button', { name: 'Remove payment' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog.textContent).toContain('2026-0007')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove payment' }))

    await waitFor(() => expect(onRemove).toHaveBeenCalledTimes(1))
    expect(getSalesOrderPaymentRemoval).toHaveBeenCalledWith('tok', 'so-1')
  })

  it('does nothing when the shop cancels', async () => {
    vi.mocked(getSalesOrderPaymentRemoval).mockResolvedValue({ ...allowed, invoice_id: null, invoice_number: null, invoice_payment_ids: [] })
    const onRemove = vi.fn()
    render(<RemovePaymentButton token="tok" order={paidOrder} onRemove={onRemove} onError={vi.fn()} />)

    fireEvent.click(await screen.findByRole('button', { name: 'Remove payment' }))
    const dialog = await screen.findByRole('alertdialog')
    expect(dialog.textContent).not.toContain('invoice')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))

    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull())
    expect(onRemove).not.toHaveBeenCalled()
  })

  it('is disabled with the reason when the payment cannot go', async () => {
    vi.mocked(getSalesOrderPaymentRemoval).mockResolvedValue({ ...allowed, allowed: false, code: 'SALES_ORDER_PAYMENT_CHANNEL_OWNED', message: 'English' })
    render(<RemovePaymentButton token="tok" order={paidOrder} onRemove={vi.fn()} onError={vi.fn()} />)

    const button = await screen.findByRole('button', { name: 'Remove payment' })
    expect(button).toBeDisabled()
    expect(button.parentElement?.getAttribute('title')).toContain('WooCommerce')
    expect(button).toHaveAccessibleDescription(/WooCommerce/)
  })

  it('shows the error when removing fails', async () => {
    vi.mocked(getSalesOrderPaymentRemoval).mockResolvedValue(allowed)
    const onError = vi.fn()
    render(<RemovePaymentButton token="tok" order={paidOrder} onRemove={vi.fn().mockRejectedValue(new Error('boom'))} onError={onError} />)

    fireEvent.click(await screen.findByRole('button', { name: 'Remove payment' }))
    fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Remove payment' }))

    await waitFor(() => expect(onError).toHaveBeenLastCalledWith('boom'))
  })

  it('is not offered for an order that is not paid', () => {
    render(<RemovePaymentButton token="tok" order={{ ...paidOrder, status: 'awaiting_payment', date_paid: null, payment_status: 'awaiting_payment' }}
      onRemove={vi.fn()} onError={vi.fn()} />)
    expect(screen.queryByRole('button', { name: 'Remove payment' })).toBeNull()
    expect(getSalesOrderPaymentRemoval).not.toHaveBeenCalled()
  })
})
