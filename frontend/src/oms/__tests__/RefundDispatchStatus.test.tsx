// @vitest-environment jsdom
import { describe, it, expect } from 'vitest'
import { render, screen } from '@testing-library/react'
import { RefundDispatchDetails } from '../RefundDispatchStatus'
import { formatDateTime } from '../../format/date'
import type { SalesOrderRefund } from '../types'

// #295 part 3: a refund paid automatically through WooCommerce says when
// it is read again, that it was, or that it was gone.
const paid: SalesOrderRefund = {
  id: 'r-1', sales_order_id: 'so-1', line_item_id: 'li-1', item_name: 'Product B', quantity: 1, amount_minor_units: 545,
  currency_code: 'EUR', state: 'paid', reason: 'out of stock', reference: 'conn-1:901', created_at: '2026-12-26T09:00:00Z',
  dispatch_state: 'paid_automatically', route: 'woocommerce', last_error: '', check_outcome: '',
}
const due = '2026-12-28T09:00:00Z'

describe('RefundDispatchDetails, read again', () => {
  it('says when a refund paid automatically is read again', () => {
    render(<RefundDispatchDetails refund={{ ...paid, recheck_due_at: due, rechecked_at: null }} />)
    expect(screen.getByText(`WooCommerce is checked again on ${formatDateTime(due)}: a payment provider may still refuse the refund.`)).toBeTruthy()
  })

  it('says why a check due could not be made yet', () => {
    render(<RefundDispatchDetails refund={{ ...paid, recheck_due_at: due, last_error: 'could not check again: connection refused' }} />)
    expect(screen.getByText('Last answer: could not check again: connection refused')).toBeTruthy()
  })

  it('says it was checked again and is still there', () => {
    const at = '2026-12-28T09:01:00Z'
    render(<RefundDispatchDetails refund={{ ...paid, recheck_due_at: due, rechecked_at: at }} />)
    expect(screen.getByText(`Checked again in WooCommerce on ${formatDateTime(at)}: the refund is still there.`)).toBeTruthy()
    expect(screen.queryByText(/is checked again on/)).toBeNull()
  })

  it('says a refund gone in the channel may have been refused, instead of the raw answer', () => {
    const at = '2026-12-28T09:01:00Z'
    render(<RefundDispatchDetails refund={{
      ...paid, state: 'open', dispatch_state: 'check_by_hand', check_outcome: 'disappeared', recheck_due_at: due, rechecked_at: at,
      last_error: 'the refund conn-1:901 is gone from the channel', channel_refund_reference: '',
    }} />)
    expect(screen.getByText(new RegExp(`^Checked again on ${formatDateTime(at)}, the refund is gone in WooCommerce: the payment provider may have refused it`))).toBeTruthy()
    expect(screen.queryByText(/Last answer/)).toBeNull()
  })

  it('shows nothing about checking again for a refund not read again', () => {
    render(<RefundDispatchDetails refund={paid} showRoute={false} />)
    expect(screen.queryByText(/checked again/i)).toBeNull()
    expect(screen.queryByText(/via/)).toBeNull()
  })

  it('leaves the route out when asked, keeping the rest', () => {
    render(<RefundDispatchDetails refund={{ ...paid, recheck_due_at: due }} showRoute={false} />)
    expect(screen.queryByText('via WooCommerce')).toBeNull()
    expect(screen.getByText(/WooCommerce is checked again on/)).toBeTruthy()
  })
})
