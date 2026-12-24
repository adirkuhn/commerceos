// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { describe, it, expect, vi, beforeEach } from 'vitest'
// routes first: it imports the page, as App does.
import { REDIRECT_ROUTES } from '../../routes'
import RefundRedirect from '../RefundRedirect'
import { REFUND_PATH, entityPath } from '../../entities/entityTypes'
import { CodedApiError } from '../../api/codedApiError'
import type { SalesOrderRefund } from '../../oms/types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../oms/api', () => ({ getSalesOrderRefund: vi.fn() }))

import * as oms from '../../oms/api'

beforeEach(() => { vi.clearAllMocks() })

function openShortLink(url: string) {
  const router = createMemoryRouter([
    { path: `${REFUND_PATH}/*`, element: <RefundRedirect /> },
    { path: '/sales-orders/*', element: <p>order page</p> },
  ], { initialEntries: [url] })
  render(<RouterProvider router={router} />)
  return { router }
}

describe('refund short link', () => {
  it('goes on to the refund’s order, replacing itself in history', async () => {
    vi.mocked(oms.getSalesOrderRefund).mockResolvedValue({ id: 'r-1', sales_order_id: 'o-1' } as SalesOrderRefund)
    const { router } = openShortLink(entityPath('refund', 'r-1'))

    await waitFor(() => expect(router.state.location.pathname).toBe(entityPath('order', 'o-1')))
    expect(await screen.findByText('order page')).toBeInTheDocument()
    expect(oms.getSalesOrderRefund).toHaveBeenCalledWith('tok', 'r-1')
    expect(router.state.historyAction).toBe('REPLACE')
  })

  it('says so when the refund cannot be found', async () => {
    vi.mocked(oms.getSalesOrderRefund).mockRejectedValue(new CodedApiError('SALES_ORDER_REFUND_NOT_FOUND', 'refund not found'))
    const { router } = openShortLink(entityPath('refund', 'gone'))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/refunds/gone')
  })

  it('is mounted at the refund path, under the sales orders page', () => {
    expect(REDIRECT_ROUTES).toContainEqual({ nav: 'sales-orders', path: `${REFUND_PATH}/*`, Component: RefundRedirect })
  })
})
