// @vitest-environment jsdom
import { screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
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
import { InvoicePayments } from '../InvoicePayments'

// The issue's example (#295): 32.70 received, 5.45 paid back for Product B.
const paidBack: Invoice = {
  ...issued(), sales_order_id: 'so-1', settlement: { credited_minor: 0, paid_minor: 2725, balance_minor: 0, state: 'paid' },
  payments: [
    { id: 'p-order', paid_on: '2026-11-04', amount_minor: 3270, note: 'Webshop revolut_cc, order CO-1042', bank_transaction_id: null, bank_link: '', created_at: '' },
    { id: 'p-back', paid_on: '2026-11-06', amount_minor: -545, note: 'Refund Product B, order CO-1042', bank_transaction_id: null, bank_link: '', created_at: '',
      refund: { id: 'r-1', sales_order_id: 'so-1', order_number: 'CO-1042', item_name: 'Product B', quantity: 1 } },
  ],
}

describe('An invoice payment that pays a refund back (#295)', () => {
  it('names the refunded item and links the refund and its order', () => {
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={paidBack} settlement={paidBack.settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')

    const row = screen.getByText('Refund Product B, order CO-1042').closest('li')!
    const refund = within(row).getByRole('link', { name: 'Refund of Product B' })
    expect(refund.getAttribute('href')).toBe('/refunds/r-1')
    expect(within(row).getByRole('link', { name: 'Order CO-1042' }).getAttribute('href')).toBe('/sales-orders/so-1')
    expect(row.id).toBe('payment-p-back')
  })

  it('links nothing on a payment that is no refund', () => {
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={paidBack} settlement={paidBack.settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')

    const row = screen.getByText('Webshop revolut_cc, order CO-1042').closest('li')!
    expect(within(row).queryByRole('link')).toBeNull()
  })

  it('names the units when more than one was refunded', () => {
    const two: Invoice = { ...paidBack, payments: [{ ...paidBack.payments[1], refund: { ...paidBack.payments[1].refund!, quantity: 2 } }] }
    renderAt(<AsRole role="customer_owner"><InvoicePayments token="t" invoice={two} settlement={two.settlement!} onChange={vi.fn()} /></AsRole>, '/invoices')
    expect(screen.getByRole('link', { name: 'Refund of 2 × Product B' })).toBeTruthy()
  })
})
