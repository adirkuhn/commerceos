// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { describe, it, expect, vi, beforeEach } from 'vitest'
// routes first: it imports the page, as App does.
import { REDIRECT_ROUTES } from '../../routes'
import ShipmentRedirect from '../ShipmentRedirect'
import { SHIPMENT_PATH, entityPath } from '../../entities/entityTypes'
import { CodedApiError } from '../../api/codedApiError'
import type { Shipment } from '../../shipping/types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../shipping/api', () => ({ getShipment: vi.fn() }))

import * as shipping from '../../shipping/api'

beforeEach(() => { vi.clearAllMocks() })

function openShortLink(url: string) {
  const router = createMemoryRouter([
    { path: `${SHIPMENT_PATH}/*`, element: <ShipmentRedirect /> },
    { path: '/sales-orders/*', element: <p>order page</p> },
  ], { initialEntries: [url] })
  render(<RouterProvider router={router} />)
  return { router }
}

describe('shipment short link', () => {
  it('goes on to the shipment’s order, replacing itself in history', async () => {
    vi.mocked(shipping.getShipment).mockResolvedValue({ id: 's-1', sales_order_id: 'o-1' } as Shipment)
    const { router } = openShortLink(entityPath('shipment', 's-1'))

    await waitFor(() => expect(router.state.location.pathname).toBe(entityPath('order', 'o-1')))
    expect(await screen.findByText('order page')).toBeInTheDocument()
    expect(shipping.getShipment).toHaveBeenCalledWith('tok', 's-1')
    expect(router.state.historyAction).toBe('REPLACE')
  })

  it('says so when the shipment cannot be found', async () => {
    vi.mocked(shipping.getShipment).mockRejectedValue(new CodedApiError('SHIPMENT_NOT_FOUND', 'shipment not found'))
    const { router } = openShortLink(entityPath('shipment', 'gone'))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/shipments/gone')
  })

  it('is mounted at the shipment path, under the sales orders page', () => {
    expect(REDIRECT_ROUTES).toContainEqual({ nav: 'sales-orders', path: `${SHIPMENT_PATH}/*`, Component: ShipmentRedirect })
  })
})
