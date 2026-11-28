// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { invoice, issued } from './fixtures'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't' }) }))
vi.mock('../api', () => ({ listInvoices: vi.fn(), invoiceSalesOrder: vi.fn() }))
const on = vi.hoisted(() => ({ invoices: true }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: (id: string) => id !== 'invoices' || on.invoices }) }))

import * as api from '../api'
import { OrderInvoiceButton } from '../OrderInvoiceButton'

beforeEach(() => {
  vi.clearAllMocks()
  on.invoices = true
})

describe('OrderInvoiceButton', () => {
  it('makes the order’s invoice and opens it', async () => {
    vi.mocked(api.listInvoices).mockResolvedValue([])
    vi.mocked(api.invoiceSalesOrder).mockResolvedValue({ ...invoice(), id: 'inv-9' })
    const { router } = renderAt(<OrderInvoiceButton salesOrderId="order-1" />, '/sales-orders/order-1')

    await userEvent.click(await screen.findByRole('button', { name: 'Convert to invoice' }))

    expect(api.invoiceSalesOrder).toHaveBeenCalledWith('t', 'order-1')
    await waitFor(() => expect(router.state.location.pathname).toBe('/invoices/inv-9'))
  })

  it('links to the invoice the order already has', async () => {
    vi.mocked(api.listInvoices).mockResolvedValue([issued()])

    renderAt(<OrderInvoiceButton salesOrderId="order-1" />, '/sales-orders/order-1')

    expect(await screen.findByRole('link', { name: 'Invoice 2026-0001' })).toHaveAttribute('href', '/invoices/inv-1')
    expect(api.listInvoices).toHaveBeenCalledWith('t', { sales_order_id: 'order-1' })
  })

  it('is not there without the Invoices module', () => {
    on.invoices = false
    renderAt(<OrderInvoiceButton salesOrderId="order-1" />, '/sales-orders/order-1')

    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    expect(api.listInvoices).not.toHaveBeenCalled()
  })
})
