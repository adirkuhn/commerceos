// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'

vi.mock('../api', () => ({ invoiceOrderPayment: vi.fn(), recordInvoiceOrderPayment: vi.fn() }))
import * as api from '../api'
import { CodedApiError } from '../../api/codedApiError'
import { OrderPaymentNotice } from '../OrderPaymentNotice'
import type { OrderPayment } from '../types'
import { issued } from './fixtures'

const payment = (p: Partial<OrderPayment>): OrderPayment => ({ state: 'none', method: 'revolut_cc', method_name: '', channel: 'woocommerce', order_number: '29675',
  paid_on: null, amount_minor: 7197, order_total_minor: 7197, note: 'Webshop revolut_cc, order 29675', ...p })

beforeEach(() => vi.clearAllMocks())

describe('OrderPaymentNotice', () => {
  it('says nothing when there is nothing to tell', async () => {
    for (const state of ['none', 'not_paid', 'recorded'] as const) {
      vi.mocked(api.invoiceOrderPayment).mockResolvedValue(payment({ state }))
      const { unmount } = renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={vi.fn()} />, '/invoices/inv-1')
      await waitFor(() => expect(api.invoiceOrderPayment).toHaveBeenCalled())
      expect(screen.queryByRole('region', { name: 'Order payment' })).not.toBeInTheDocument()
      unmount()
    }
  })

  it('points to where an account is set for a method without one', async () => {
    vi.mocked(api.invoiceOrderPayment).mockResolvedValue(payment({ state: 'no_account' }))
    renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={vi.fn()} />, '/invoices/inv-1')

    const notice = await screen.findByRole('region', { name: 'Order payment' })
    expect(notice).toHaveTextContent('Order paid with revolut_cc. Set where its money goes under Payment methods to record such payments by themselves.')
    expect(screen.getByRole('link', { name: 'Payment methods' })).toHaveAttribute('href', '/settings/payment-methods')
    expect(screen.queryByRole('button', { name: "Record the order's payment" })).not.toBeInTheDocument()
  })

  it('says the customer gets no payment reminders while the payment is not recorded', async () => {
    for (const state of ['ready', 'no_account', 'not_booked', 'amounts_differ'] as const) {
      vi.mocked(api.invoiceOrderPayment).mockResolvedValue(payment({ state, paid_on: '2026-11-21' }))
      const { unmount } = renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={vi.fn()} />, '/invoices/inv-1')

      expect(await screen.findByRole('region', { name: 'Order payment' }))
        .toHaveTextContent('The customer paid at checkout, so no payment reminders go out for this invoice.')
      unmount()
    }
  })

  it('names the method as the shop does', async () => {
    vi.mocked(api.invoiceOrderPayment).mockResolvedValue(payment({ state: 'no_account', method_name: 'Revolut card' }))
    renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={vi.fn()} />, '/invoices/inv-1')

    expect(await screen.findByRole('region', { name: 'Order payment' })).toHaveTextContent('Order paid with Revolut card.')
  })

  it('says an order without a payment method is recorded by hand, not mapped', async () => {
    vi.mocked(api.invoiceOrderPayment).mockResolvedValue(payment({ state: 'no_account', method: '', channel: 'manual' }))
    renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={vi.fn()} />, '/invoices/inv-1')

    const notice = await screen.findByRole('region', { name: 'Order payment' })
    expect(notice).toHaveTextContent("The order carries no payment method, so its payment can't be recorded by itself. Record it on the invoice by hand.")
    expect(notice).not.toHaveTextContent('Order paid with .')
    expect(screen.queryByRole('link', { name: 'Payment methods' })).not.toBeInTheDocument()
  })

  it('says why amounts that differ are left', async () => {
    vi.mocked(api.invoiceOrderPayment).mockResolvedValue(payment({ state: 'amounts_differ', order_total_minor: 7300 }))
    renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={vi.fn()} />, '/invoices/inv-1')

    expect(await screen.findByRole('region', { name: 'Order payment' })).toHaveTextContent(/The order was paid .*73\.00.*, the invoice comes to .*71\.97.*\. Record the payment by hand\./)
  })

  it('records the order payment once it can be', async () => {
    const onChange = vi.fn()
    vi.mocked(api.invoiceOrderPayment).mockResolvedValue(payment({ state: 'ready', paid_on: '2026-11-21' }))
    vi.mocked(api.recordInvoiceOrderPayment).mockResolvedValue({ ...issued(), updated_at: 'later' })
    renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={onChange} />, '/invoices/inv-1')

    const notice = await screen.findByRole('region', { name: 'Order payment' })
    expect(notice).toHaveTextContent('Order paid with revolut_cc on 21/11/2026.')
    await userEvent.click(screen.getByRole('button', { name: "Record the order's payment" }))

    expect(api.recordInvoiceOrderPayment).toHaveBeenCalledWith('t', issued().id)
    await waitFor(() => expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ updated_at: 'later' })))
  })

  it('says why it could not record', async () => {
    vi.mocked(api.invoiceOrderPayment).mockResolvedValue(payment({ state: 'ready', paid_on: '2026-11-21' }))
    vi.mocked(api.recordInvoiceOrderPayment).mockRejectedValue(new CodedApiError('INVOICE_ORDER_PAYMENT_DIFFERS', 'differs'))
    renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={vi.fn()} />, '/invoices/inv-1')

    await userEvent.click(await screen.findByRole('button', { name: "Record the order's payment" }))

    expect(await screen.findByRole('alert')).toHaveTextContent('The order was paid a different amount than the invoice comes to.')
  })

  it('says when the order payment could not be read', async () => {
    vi.mocked(api.invoiceOrderPayment).mockRejectedValue(new CodedApiError('INTERNAL', 'boom'))
    renderAt(<OrderPaymentNotice token="t" invoice={issued()} onChange={vi.fn()} />, '/invoices/inv-1')

    const notice = await screen.findByRole('region', { name: 'Order payment' })
    expect(within(notice).getByRole('alert')).toHaveTextContent('Something went wrong on our side. Please try again.')
    expect(within(notice).queryByRole('button')).not.toBeInTheDocument()
  })
})
