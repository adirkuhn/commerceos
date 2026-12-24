import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../oms/api', () => ({ getSalesOrder: vi.fn(), getSalesOrderRefund: vi.fn() }))

import * as oms from '../../oms/api'
import type { SalesOrderRefund } from '../../oms/types'
import { forgetSummaries, loadSummary } from '../summaries'

beforeEach(() => {
  vi.clearAllMocks()
  forgetSummaries()
})

const refund: SalesOrderRefund = {
  id: 'r-1', sales_order_id: 'o-1', line_item_id: 'li-1', item_name: 'Product B', quantity: 1, amount_minor_units: 545,
  currency_code: 'EUR', state: 'open', reason: 'out of stock', reference: '', created_at: '2026-12-01T09:00:00Z',
}

describe('refund summary', () => {
  it('names the refunded item, open, with the amount owed back and its order', async () => {
    vi.mocked(oms.getSalesOrderRefund).mockResolvedValue(refund)
    vi.mocked(oms.getSalesOrder).mockResolvedValue({ sales_order: { number: 1042 } } as never)

    const s = await loadSummary('t', 'refund', 'r-1')

    expect(oms.getSalesOrderRefund).toHaveBeenCalledWith('t', 'r-1')
    expect(s).toEqual({
      title: 'Product B', status: 'open',
      facts: [
        { label: 'amount', kind: 'money', minor: 545, currency: 'EUR' },
        { label: 'order', kind: 'text', value: '#1042' },
      ],
    })
  })

  it('says when a paid refund was paid back, and goes without its order when it cannot be read', async () => {
    vi.mocked(oms.getSalesOrderRefund).mockResolvedValue({ ...refund, quantity: 2, state: 'paid', paid_on: '2026-12-20' })
    vi.mocked(oms.getSalesOrder).mockRejectedValue(new Error('gone'))

    const s = await loadSummary('t', 'refund', 'r-1')

    expect(s.title).toBe('2 × Product B')
    expect(s.status).toBe('paid')
    expect(s.facts.map(f => f.label)).toEqual(['amount', 'paidOn'])
  })
})
