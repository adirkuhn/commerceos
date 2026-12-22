// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import type { OrderOffTotal } from '../../oms/orderChecks/types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
vi.mock('../../oms/orderChecks/api', () => ({ spreadPOSDiscounts: vi.fn(), listOrdersOffTotal: vi.fn() }))
import * as api from '../../oms/orderChecks/api'
import { OrdersOffTotalPage } from '../settings/OrdersOffTotalPage'

const row = (over: Partial<OrderOffTotal>): OrderOffTotal => ({
  id: 'o1', number: 'T-101', origin: 'pos', currency_code: 'EUR', occurred_at: '2026-10-01T12:00:00Z',
  total_minor_units: 900, lines_total_minor_units: 1000, tax_total_minor_units: 74, lines_tax_minor_units: 83,
  discount_total_minor_units: 100, ...over,
})

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listOrdersOffTotal).mockImplementation(async (_t, _check, cursor) =>
    cursor ? { orders: [row({ id: 'o2', number: 'W-7', origin: 'woocommerce' })], next_cursor: null } : { orders: [row({})], next_cursor: 'o1' })
})

describe('OrdersOffTotalPage', () => {
  it('lists the orders that do not add up, with what they are off by', async () => {
    renderAt(<OrdersOffTotalPage />, '/settings/bookkeeping/orders-off-total')
    const link = await screen.findByRole('link', { name: 'T-101' })
    expect(link).toHaveAttribute('href', '/sales-orders/o1')
    const cells = screen.getAllByRole('row')[1]
    expect(cells).toHaveTextContent('Till')
    expect(cells).toHaveTextContent('-€1.00')
    expect(cells).toHaveTextContent('-€0.09')
    expect(api.listOrdersOffTotal).toHaveBeenCalledWith('t', 'total', null, 50)
  })

  it('pages forward and back', async () => {
    renderAt(<OrdersOffTotalPage />, '/settings/bookkeeping/orders-off-total')
    await userEvent.click(await screen.findByRole('button', { name: 'Next' }))
    expect(await screen.findByRole('link', { name: 'W-7' })).toBeInTheDocument()
    expect(api.listOrdersOffTotal).toHaveBeenLastCalledWith('t', 'total', 'o1', 50)
    expect(screen.getByRole('button', { name: 'Next' })).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Previous' }))
    expect(await screen.findByRole('link', { name: 'T-101' })).toBeInTheDocument()
  })

  it('compares the VAT from the first page', async () => {
    renderAt(<OrdersOffTotalPage />, '/settings/bookkeeping/orders-off-total')
    await screen.findByRole('link', { name: 'T-101' })
    await userEvent.click(screen.getByRole('radio', { name: 'VAT' }))
    await waitFor(() => expect(api.listOrdersOffTotal).toHaveBeenLastCalledWith('t', 'vat', null, 50))
  })

  it('says when every order adds up', async () => {
    vi.mocked(api.listOrdersOffTotal).mockResolvedValue({ orders: [], next_cursor: null })
    renderAt(<OrdersOffTotalPage />, '/settings/bookkeeping/orders-off-total')
    expect(await screen.findByRole('status')).toHaveTextContent('Every order adds up.')
  })
})
