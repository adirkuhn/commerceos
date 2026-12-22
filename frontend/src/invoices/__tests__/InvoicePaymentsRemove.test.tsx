// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { AsRole } from '../../test/sessionRole'
import { issued } from './fixtures'
import type { Invoice } from '../types'

vi.mock('../api', () => ({
  getInvoice: vi.fn(), invoicePayment: vi.fn(), deletePayment: vi.fn(), recordPayment: vi.fn(),
}))
vi.mock('../../oms/api', () => ({ getSalesOrderPaymentRemoval: vi.fn() }))
vi.mock('../../bank/PaymentDuplicates', () => ({ PaidTwice: () => null }))
vi.mock('../../bank/PaidViaBank', () => ({ PaidViaBank: () => null, usePaidLinks: () => ({}) }))
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
import * as invoicesApi from '../api'
import * as omsApi from '../../oms/api'
import { InvoicePayments } from '../InvoicePayments'

const fromOrder: Invoice = { ...issued(), sales_order_id: 'so-1', settlement: { credited_minor: 0, paid_minor: 2725, balance_minor: 0, state: 'paid' },
  payments: [{ id: 'p-order', paid_on: '2026-11-04', amount_minor: 2725, note: 'Till Cash, order 1001', bank_transaction_id: null, bank_link: '', created_at: '' }] }

const removal = (ids: string[], allowed = true) => ({ allowed, code: allowed ? '' : 'SALES_ORDER_PAYMENT_CHANNEL_OWNED', message: '',
  invoice_id: 'inv-1', invoice_number: '2026-0001', invoice_payment_ids: ids })

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(invoicesApi.invoicePayment).mockResolvedValue({ says_paid: false } as Awaited<ReturnType<typeof invoicesApi.invoicePayment>>)
})
afterEach(() => { vi.unstubAllGlobals() })

async function askToRemove(invoice: Invoice) {
  renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={invoice} settlement={invoice.settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')
  await userEvent.click(screen.getByRole('button', { name: /^Remove payment of/ }))
  return within(await screen.findByRole('alertdialog'))
}

describe('Deleting an invoice payment (#282)', () => {
  it('says the order becomes unpaid too when the payment came from it', async () => {
    vi.mocked(omsApi.getSalesOrderPaymentRemoval).mockResolvedValue(removal(['p-order']))
    const dialog = await askToRemove(fromOrder)
    expect(dialog.getByText(/the order loses its payment too/)).toBeTruthy()
    expect(omsApi.getSalesOrderPaymentRemoval).toHaveBeenCalledWith('t', 'so-1')
  })

  it('says nothing of the order for a payment from elsewhere', async () => {
    vi.mocked(omsApi.getSalesOrderPaymentRemoval).mockResolvedValue(removal([]))
    const dialog = await askToRemove(fromOrder)
    await waitFor(() => expect(dialog.queryByText(/the order loses its payment too/)).toBeNull())
  })

  it('does not ask the order of an invoice made without one', async () => {
    const dialog = await askToRemove({ ...fromOrder, sales_order_id: null })
    expect(dialog.queryByText(/the order loses its payment too/)).toBeNull()
    expect(omsApi.getSalesOrderPaymentRemoval).not.toHaveBeenCalled()
  })
})
