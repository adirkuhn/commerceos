// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { describe, it, expect, vi, beforeEach } from 'vitest'
// routes first: it imports the page, as App does.
import { REDIRECT_ROUTES } from '../../routes'
import SkuRedirect from '../SkuRedirect'
import { SKU_PATH, entityPath } from '../../entities/entityTypes'
import { CodedApiError } from '../../api/codedApiError'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn() }))

import * as pms from '../../pms/api'

beforeEach(() => { vi.clearAllMocks() })

// The short link, with the product page it goes on to.
function openShortLink(url: string) {
  const router = createMemoryRouter([
    { path: `${SKU_PATH}/*`, element: <SkuRedirect /> },
    { path: '/products/*', element: <p>product page</p> },
  ], { initialEntries: [url] })
  render(<RouterProvider router={router} />)
  return { router }
}

describe('SKU short link', () => {
  it('goes on to the SKU’s product, replacing itself in history', async () => {
    vi.mocked(pms.getSKUSummary).mockResolvedValue({
      id: 'sku-1', sku_code: 'FAR-500', product_id: 'p-1', product_name: 'Farofa', variant_id: 'v-1', variant_name: '',
      unit_type: 'unit', price_minor_units: 450, currency_code: 'EUR',
    })
    const { router } = openShortLink(entityPath('sku', 'sku-1'))

    await waitFor(() => expect(router.state.location.pathname).toBe('/products/p-1'))
    expect(screen.getByText('product page')).toBeInTheDocument()
    expect(pms.getSKUSummary).toHaveBeenCalledWith('tok', 'sku-1')
    expect(router.state.historyAction).toBe('REPLACE')
  })

  it('says so when the SKU cannot be found', async () => {
    vi.mocked(pms.getSKUSummary).mockRejectedValue(new CodedApiError('SKU_NOT_FOUND', 'sku not found'))
    const { router } = openShortLink(entityPath('sku', 'gone'))

    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(router.state.location.pathname).toBe('/skus/gone')
  })

  it('is mounted at the SKU path, under the catalog’s products page', () => {
    expect(REDIRECT_ROUTES).toContainEqual({ nav: 'products', path: `${SKU_PATH}/*`, Component: SkuRedirect })
  })
})
