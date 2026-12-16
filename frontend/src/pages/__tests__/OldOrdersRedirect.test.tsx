// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { describe, it, expect } from 'vitest'
import { navItemToPath, REDIRECT_ROUTES } from '../../routes'
import OldOrdersRedirect, { OLD_ORDERS_PATH } from '../OldOrdersRedirect'

function open(url: string) {
  const router = createMemoryRouter([
    { path: `${OLD_ORDERS_PATH}/*`, element: <OldOrdersRedirect /> },
    { path: `${navItemToPath('sales-orders')}/*`, element: <p>sales orders page</p> },
  ], { initialEntries: [url] })
  render(<RouterProvider router={router} />)
  return router
}

describe('the old /orders address', () => {
  it.each([OLD_ORDERS_PATH, `${OLD_ORDERS_PATH}/ORD-10042`])('%s goes on to Sales Orders, replacing itself in history', async url => {
    const router = open(url)

    await waitFor(() => expect(router.state.location.pathname).toBe(navItemToPath('sales-orders')))
    expect(await screen.findByText('sales orders page')).toBeInTheDocument()
    expect(router.state.historyAction).toBe('REPLACE')
  })

  it('is mounted as a short link under Sales Orders', () => {
    expect(REDIRECT_ROUTES).toContainEqual({ nav: 'sales-orders', path: `${OLD_ORDERS_PATH}/*`, Component: OldOrdersRedirect })
  })
})
