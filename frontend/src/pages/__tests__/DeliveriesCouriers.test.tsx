// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderAt } from '../../test/renderAt'
import Deliveries from '../Deliveries'
import type { DeliveryStop } from '../../deliveries/types'

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
vi.mock('../../deliveries/api', () => ({ getDeliveryDay: vi.fn() }))
vi.mock('../../deliveries/routeApi', () => ({ getDeliveryRouting: vi.fn().mockResolvedValue({ connected: false, start: 'Shop 1, 1000 AA Amsterdam, NL' }) }))
vi.mock('../../deliveries/couriers/useOrderCouriers', () => {
  const state = {
    couriers: [{ id: 'c-1', name: 'Anna', phone: '', active: true }],
    names: new Map([['so-1', 'Anna']]),
    courierOf: new Map([['so-1', 'c-1']]),
    refresh: () => {},
  }
  return { useOrderCouriers: () => state }
})

import * as deliveriesApi from '../../deliveries/api'

function stop(id: string, number: string): DeliveryStop {
  return {
    sales_order_id: id, number, status: 'processing', slot_start: '09:00', slot_end: '12:00', presence_confirmed_at: null,
    recipient: { name: `Name ${number}`, company: '', address_1: 'Damrak 1', address_2: '', postcode: '1012 LG', city: 'Amsterdam', country: 'NL', phone: '', email: '' },
    customer_note: '', has_cold_chain: false, lines: [],
  }
}

beforeEach(() => {
  vi.mocked(deliveriesApi.getDeliveryDay).mockResolvedValue({ date: '2026-12-12', stops: [stop('so-1', '1001'), stop('so-2', '1002')] })
})

describe('Deliveries page couriers', () => {
  it('shows each stop’s courier and a route per courier', async () => {
    renderAt(<Deliveries />, '/deliveries', '/deliveries?date=2026-12-12')

    const stops = await screen.findAllByTestId('delivery-stop')
    expect(within(stops[0]).getByTestId('stop-courier')).toHaveTextContent('Courier: Anna')
    expect(within(stops[1]).getByTestId('stop-courier')).toHaveTextContent('Courier: No courier')
    const routes = screen.getAllByTestId('courier-route')
    expect(routes.map(r => within(r).getByRole('heading').textContent)).toEqual(['Route · Anna', 'Route · No courier'])
  })

  it('filters on a courier in the URL', async () => {
    const { router } = renderAt(<Deliveries />, '/deliveries', '/deliveries?date=2026-12-12')
    await screen.findAllByTestId('delivery-stop')

    await userEvent.selectOptions(screen.getByLabelText('Courier'), 'none')

    await waitFor(() => expect(router.state.location.search).toBe('?date=2026-12-12&courier=none'))
    const stops = screen.getAllByTestId('delivery-stop')
    expect(stops).toHaveLength(1)
    expect(within(stops[0]).getByText('#1002')).toBeInTheDocument()
    expect(screen.getAllByTestId('courier-route')).toHaveLength(1)
  })

  it('reads the filter from the URL', async () => {
    renderAt(<Deliveries />, '/deliveries', '/deliveries?date=2026-12-12&courier=c-1')
    const stops = await screen.findAllByTestId('delivery-stop')
    expect(stops).toHaveLength(1)
    expect(screen.getByLabelText('Courier')).toHaveValue('c-1')
  })
})
