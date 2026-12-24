// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it } from 'vitest'
import { issued } from './fixtures'
import { CreditNoteRefunds } from '../CreditNoteRefunds'
import type { Invoice } from '../types'

// The issue's example (#295): Product B refunded after the invoice was
// issued; the credit note names it, and whether it was paid back.
const note: Invoice = {
  ...issued(), id: 'cn-1', credits_invoice_id: 'inv-1', credits_invoice_number: '2026-0001',
  credited_refunds: [
    { id: 'r-1', sales_order_id: 'so-1', order_number: 'CO-1042', item_name: 'Product B', quantity: 1, amount_minor: 545,
      currency: 'EUR', paid_on: '2026-12-22', invoice_payment_id: 'pay-2' },
    { id: 'r-2', sales_order_id: 'so-1', order_number: 'CO-1042', item_name: 'Product A', quantity: 2, amount_minor: 2180,
      currency: 'EUR', paid_on: null, invoice_payment_id: null },
  ],
}

describe('CreditNoteRefunds', () => {
  it('lists the refunds it credits, linked to the refund, its order and the payment back on the invoice', () => {
    render(<MemoryRouter><CreditNoteRefunds invoice={note} /></MemoryRouter>)

    const list = screen.getByRole('region', { name: 'For refunds' })
    const paid = within(list).getByRole('link', { name: 'Refund of Product B' }).closest('li')!
    expect(within(paid).getByRole('link', { name: 'Refund of Product B' })).toHaveAttribute('href', '/refunds/r-1')
    expect(within(paid).getByRole('link', { name: 'Order CO-1042' })).toHaveAttribute('href', '/sales-orders/so-1')
    expect(within(paid).getByRole('link', { name: 'Payment on the invoice' })).toHaveAttribute('href', '/invoices/inv-1#payment-pay-2')
    expect(paid.textContent).toContain('Paid back on')
    expect(paid.textContent).toContain('-€5.45')

    const open = within(list).getByRole('link', { name: 'Refund of 2 × Product A' }).closest('li')!
    expect(open.textContent).toContain('Not paid back yet')
    expect(within(open).queryByRole('link', { name: 'Payment on the invoice' })).toBeNull()
  })

  it('shows nothing on an invoice, or a credit note made for no refund', () => {
    const { container, rerender } = render(<MemoryRouter><CreditNoteRefunds invoice={{ ...note, credits_invoice_id: null }} /></MemoryRouter>)
    expect(container).toBeEmptyDOMElement()
    rerender(<MemoryRouter><CreditNoteRefunds invoice={{ ...note, credited_refunds: [] }} /></MemoryRouter>)
    expect(container).toBeEmptyDOMElement()
  })
})
