// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { issued } from './fixtures'
import { InvoiceView } from '../InvoiceView'

describe('InvoiceView', () => {
  it('shows an issued invoice as sent, without editing', () => {
    renderAt(<InvoiceView invoice={{ ...issued(), overdue: true, sales_order_id: 'order-1', reference: 'CO-1042' }} onClose={vi.fn()} />, '/invoices/inv-1')

    expect(screen.getByRole('heading', { name: /Invoice 2026-0001/ })).toBeInTheDocument()
    expect(screen.getByText('Overdue')).toBeInTheDocument()
    expect(screen.getByText('Jan Voorbeeld')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'CO-1042' })).toHaveAttribute('href', '/sales-orders/order-1')
    expect(screen.getByText('€27.25')).toBeInTheDocument()
    expect(screen.queryByRole('textbox')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Issue|Save/ })).not.toBeInTheDocument()
  })
})
