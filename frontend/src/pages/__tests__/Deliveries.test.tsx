// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import Deliveries from '../Deliveries'
import type { DeliveryStop } from '../../deliveries/types'

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
vi.mock('../../deliveries/api', () => ({ getDeliveryDay: vi.fn() }))
vi.mock('../../pms/api', () => ({ getSKUSummary: vi.fn().mockRejectedValue(new Error('offline')) }))
vi.mock('../../deliveries/routeApi', () => ({ getDeliveryRouting: vi.fn().mockResolvedValue({ connected: false, start: 'Shop 1, 1000 AA Amsterdam, NL' }) }))

import * as deliveriesApi from '../../deliveries/api'

function stop(overrides: Partial<DeliveryStop> = {}): DeliveryStop {
  return {
    sales_order_id: 'so-1', number: '1001', status: 'processing', slot_start: '09:00', slot_end: '22:00', presence_confirmed_at: null,
    recipient: { name: 'Jane Doe', company: '', address_1: 'Damrak 1', address_2: '', postcode: '1012 LG', city: 'Amsterdam', country: 'NL', phone: '+31 6 1234', email: '' },
    customer_note: 'Ring twice', has_cold_chain: true,
    lines: [{ name: 'Ice cream', sku_id: 'sku-i1', sku_code: 'I1', quantity: 2, cold_chain: true }, { name: 'Bread', sku_id: 'sku-b1', sku_code: 'B1', quantity: 1, cold_chain: false }],
    ...overrides,
  }
}

beforeEach(() => {
  vi.mocked(deliveriesApi.getDeliveryDay).mockReset()
  vi.mocked(deliveriesApi.getDeliveryDay).mockImplementation(async (_t, date) => ({ date, stops: [] }))
})

describe('Deliveries page', () => {
  it("shows the day's stops in order with what the driver needs", async () => {
    vi.mocked(deliveriesApi.getDeliveryDay).mockResolvedValue({ date: '2026-12-12', stops: [
      stop(),
      stop({ sales_order_id: 'so-2', number: '1002', slot_start: '', slot_end: '', presence_confirmed_at: '2026-12-10T10:00:00Z', has_cold_chain: false, customer_note: '',
        lines: [{ name: 'Bread', sku_code: 'B1', quantity: 3, cold_chain: false }] }),
    ] })

    renderAt(<Deliveries />, '/deliveries', '/deliveries?date=2026-12-12')

    const stops = await screen.findAllByTestId('delivery-stop')
    expect(deliveriesApi.getDeliveryDay).toHaveBeenCalledWith('test-token', '2026-12-12')
    expect(within(screen.getByTestId('day-summary')).getByText('2 stops')).toBeInTheDocument()
    expect(within(stops[0]).getByText('09:00–22:00')).toBeInTheDocument()
    expect(within(stops[0]).getByText('Presence not confirmed')).toBeInTheDocument()
    expect(within(stops[0]).getByText('Has cold items')).toBeInTheDocument()
    expect(within(stops[0]).getByText('Ring twice')).toBeInTheDocument()
    expect(within(stops[0]).getByText('1012 LG Amsterdam')).toBeInTheDocument()
    expect(within(stops[0]).getByRole('link', { name: 'Open order 1001' })).toHaveAttribute('href', '/sales-orders/so-1')
    expect(within(stops[1]).getByText('Any time')).toBeInTheDocument()
    expect(within(stops[1]).getByText('Someone home')).toBeInTheDocument()
  })

  it('adds up the packing list over every stop, cold items first', async () => {
    vi.mocked(deliveriesApi.getDeliveryDay).mockResolvedValue({ date: '2026-12-12', stops: [
      stop(), stop({ sales_order_id: 'so-2', number: '1002', lines: [{ name: 'Bread', sku_code: 'B1', quantity: 3, cold_chain: false }] }),
    ] })

    renderAt(<Deliveries />, '/deliveries', '/deliveries?date=2026-12-12')

    const list = (await screen.findByText('Items')).closest('section') as HTMLElement
    const rows = within(list).getAllByRole('listitem')
    expect(rows[0]).toHaveTextContent(/2×\s*Ice cream\s*I1\s*Cold/)
    expect(rows[1]).toHaveTextContent('4×BreadB1')
  })

  it('links each item, in the packing list and on a stop, to its SKU with the SKU’s card', async () => {
    vi.mocked(deliveriesApi.getDeliveryDay).mockResolvedValue({ date: '2026-12-12', stops: [
      stop({ lines: [{ name: 'Ice cream', sku_id: 'sku-i1', sku_code: 'I1', quantity: 2, cold_chain: true }, { name: 'Free gift', sku_id: null, sku_code: '', quantity: 1, cold_chain: false }] }),
    ] })

    renderAt(<Deliveries />, '/deliveries', '/deliveries?date=2026-12-12')

    const list = (await screen.findByText('Items')).closest('section') as HTMLElement
    expect(within(list).getByRole('link', { name: 'Ice cream' })).toHaveAttribute('href', '/skus/sku-i1')
    await expectHoverCard(within(list).getByText('Ice cream'), '/skus/sku-i1')
    const [card] = screen.getAllByTestId('delivery-stop')
    await expectHoverCard(within(card).getByText('Ice cream'), '/skus/sku-i1')
    expect(screen.queryByRole('link', { name: 'Free gift' })).toBeNull()
  })

  it('steps to the next and previous day in the URL', async () => {
    const { router } = renderAt(<Deliveries />, '/deliveries', '/deliveries?date=2026-12-12')
    await screen.findByText('No deliveries booked for this day.')

    await userEvent.click(screen.getByRole('button', { name: 'Next day' }))
    await waitFor(() => expect(router.state.location.search).toBe('?date=2026-12-13'))
    await waitFor(() => expect(deliveriesApi.getDeliveryDay).toHaveBeenLastCalledWith('test-token', '2026-12-13'))

    await userEvent.click(screen.getByRole('button', { name: 'Previous day' }))
    await userEvent.click(screen.getByRole('button', { name: 'Previous day' }))
    await waitFor(() => expect(router.state.location.search).toBe('?date=2026-12-11'))
  })

  it('shows a load failure', async () => {
    vi.mocked(deliveriesApi.getDeliveryDay).mockRejectedValue(new Error('down'))

    renderAt(<Deliveries />, '/deliveries', '/deliveries?date=2026-12-12')

    expect(await screen.findByRole('alert')).toHaveTextContent('down')
  })
})
