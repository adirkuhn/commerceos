// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useSalesOrderDetail } from '../useSalesOrderDetail'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'

// #295: "Mark as paid" on a refund is offered for the rules of
// salesOrders.markRefundPaid; against the real client it calls only that
// action's routes.
afterEach(() => { vi.unstubAllGlobals() })

describe('refund routes', () => {
  it('marks a refund paid through the routes of salesOrders.markRefundPaid', async () => {
    const writes = recordWrites(method => (method === 'GET'
      ? { sales_order: { id: 'so-1' }, line_items: [], refunds: [] }
      : { id: 'r-1', state: 'paid' }))
    const { result } = renderHook(() => useSalesOrderDetail('tok', 'so-1'))
    await waitFor(() => expect(result.current.detail).not.toBeNull())

    await act(async () => {
      await result.current.markRefundPaid('r-1', { paid_on: '2026-12-22', reference: 're_1' })
    })

    expect(writes).toEqual(['POST /api/v1/sales-orders/so-1/refunds/r-1/mark-paid'])
    expectWritesCoveredBy('salesOrders.markRefundPaid', writes)
  })
})
