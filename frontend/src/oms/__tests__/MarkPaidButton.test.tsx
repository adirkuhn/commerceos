// @vitest-environment jsdom
import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { MarkPaidButton, canMarkPaid } from '../MarkPaidButton'
import type { SalesOrder } from '../types'

const order = (over: Partial<SalesOrder>): SalesOrder => ({ id: 'so-1', status: 'awaiting_payment', date_paid: null, ...over }) as SalesOrder

describe('canMarkPaid', () => {
  it('is true for an order waiting for its payment', () => {
    for (const status of ['awaiting_payment', 'pending', 'on-hold'] as const) {
      expect(canMarkPaid(order({ status }))).toBe(true)
    }
  })
  it('is false once paid, or for a closed order', () => {
    expect(canMarkPaid(order({ date_paid: '2026-12-09T10:00:00Z' }))).toBe(false)
    for (const status of ['processing', 'shipped', 'completed', 'cancelled', 'failed', 'refunded'] as const) {
      expect(canMarkPaid(order({ status }))).toBe(false)
    }
  })
})

describe('MarkPaidButton', () => {
  it('marks the order paid', async () => {
    const onMarkPaid = vi.fn().mockResolvedValue(undefined)
    render(<MarkPaidButton order={order({})} onMarkPaid={onMarkPaid} onError={vi.fn()} />)

    fireEvent.click(screen.getByRole('button', { name: 'Mark as paid' }))

    await waitFor(() => expect(onMarkPaid).toHaveBeenCalledTimes(1))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Mark as paid' })).not.toBeDisabled())
  })

  it('shows the API error', async () => {
    const onError = vi.fn()
    render(<MarkPaidButton order={order({})} onMarkPaid={vi.fn().mockRejectedValue(new Error('boom'))} onError={onError} />)

    fireEvent.click(screen.getByRole('button', { name: 'Mark as paid' }))

    await waitFor(() => expect(onError).toHaveBeenLastCalledWith(expect.any(String)))
    expect(onError.mock.calls[onError.mock.calls.length - 1][0]).not.toBe('')
  })

  it('is not offered for a paid order', () => {
    render(<MarkPaidButton order={order({ status: 'processing' })} onMarkPaid={vi.fn()} onError={vi.fn()} />)
    expect(screen.queryByRole('button', { name: 'Mark as paid' })).toBeNull()
  })
})
