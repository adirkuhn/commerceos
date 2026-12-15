// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { describe, it, expect, vi, beforeEach } from 'vitest'
// routes first: it imports the page, as App does.
import { REDIRECT_ROUTES } from '../../routes'
import LotRedirect from '../LotRedirect'
import { LOT_PATH, entityPath } from '../../entities/entityTypes'
import { inventoryPaths } from '../../inventory/inventoryRoutes'
import { CodedApiError } from '../../api/codedApiError'
import type { Batch } from '../../inventory/types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../inventory/api', () => ({ getBatch: vi.fn() }))
vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn() }))

import * as inventory from '../../inventory/api'
import * as pms from '../../pms/api'

beforeEach(() => { vi.clearAllMocks() })

function openShortLink(url: string) {
  const router = createMemoryRouter([
    { path: `${LOT_PATH}/*`, element: <LotRedirect /> },
    { path: '/inventory/*', element: <p>lot history</p> },
  ], { initialEntries: [url] })
  render(<RouterProvider router={router} />)
  return { router }
}

describe('lot short link', () => {
  it('goes on to the lot’s movement history under its product and SKU, replacing itself in history', async () => {
    vi.mocked(inventory.getBatch).mockResolvedValue({ id: 'b-1', sku_id: 'sku-1', warehouse_id: 'w-1', lot_number: 'L-1', quantity: 3 } as Batch)
    vi.mocked(pms.getSKUSummary).mockResolvedValue({
      id: 'sku-1', sku_code: 'FAR-500', product_id: 'p-1', product_name: 'Farofa', variant_id: 'v-1', variant_name: '',
      unit_type: 'unit', price_minor_units: 450, currency_code: 'EUR',
    })
    const { router } = openShortLink(entityPath('lot', 'b-1'))

    await waitFor(() => expect(router.state.location.pathname).toBe(inventoryPaths.batchHistory('p-1', 'sku-1', 'b-1')))
    expect(await screen.findByText('lot history')).toBeInTheDocument()
    expect(inventory.getBatch).toHaveBeenCalledWith('tok', 'b-1')
    expect(pms.getSKUSummary).toHaveBeenCalledWith('tok', 'sku-1')
    expect(router.state.historyAction).toBe('REPLACE')
  })

  it('says so when the lot cannot be found', async () => {
    vi.mocked(inventory.getBatch).mockRejectedValue(new CodedApiError('BATCH_NOT_FOUND', 'batch not found'))
    const { router } = openShortLink(entityPath('lot', 'gone'))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/lots/gone')
  })

  it('is mounted at the lot path, under the inventory page', () => {
    expect(REDIRECT_ROUTES).toContainEqual({ nav: 'inventory', path: `${LOT_PATH}/*`, Component: LotRedirect })
  })
})
